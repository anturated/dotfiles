package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/charmbracelet/huh"
)

const answersVersion = 1

const (
	kindExisting  = "existing"
	kindDefaults  = "defaults"
	kindCustomize = "customize"
	kindServer    = "server"
	kindRepair    = "repair"
)

type Profiles struct {
	Graphical      bool `json:"graphical"`
	Workstation    bool `json:"workstation"`
	Gaming         bool `json:"gaming"`
	Laptop         bool `json:"laptop"`
	Virtualisation bool `json:"virtualisation"`
	QemuGuest      bool `json:"qemuGuest"`
	Headless       bool `json:"headless"`
	Server         bool `json:"server"`
	AppStore       bool `json:"appStore"`

	// not a profile, ceirios.system.security.binaries. asked next to the app store.
	Binaries bool `json:"binaries,omitempty"`
}

type Target struct {
	Action string `json:"action"`         // boot: use/create, root: keep/create, home: none/format/keep/create
	Path   string `json:"path,omitempty"` // existing partition
	Disk   string `json:"disk,omitempty"` // where to create one
}

type DiskPlan struct {
	Mode    string   `json:"mode"`           // nuke or manual
	Disk    string   `json:"disk,omitempty"` // nuke target
	Erase   []string `json:"erase,omitempty"`
	Boot    Target   `json:"boot"`
	Root    Target   `json:"root"`
	Home    Target   `json:"home"`
	SwapGiB int      `json:"swap_gib"`

	SwapAsked bool `json:"swap_asked,omitempty"`

	// system size when it shares its free space with a new /home ("split")
	RootGiB int `json:"root_gib,omitempty"`
}

type Answers struct {
	Version  int    `json:"version"`
	Kind     string `json:"kind"`
	Hostname string `json:"hostname"`

	// new desktops
	Username     string `json:"username,omitempty"`
	PasswordHash string `json:"password_hash,omitempty"`

	// servers pick an existing user
	ServerUser string     `json:"server_user,omitempty"`
	Network    *StaticNet `json:"network,omitempty"`

	// existing profiles
	KeysDir string `json:"keys_dir,omitempty"`

	Profiles Profiles `json:"profiles"`
	Keyboard string   `json:"keyboard,omitempty"`
	TimeZone string   `json:"timezone,omitempty"`

	Hardware Hardware `json:"hardware"`
	Disk     DiskPlan `json:"disk"`

	// filled in during the install, whoever owns the flake
	Owner string `json:"owner,omitempty"`

	// past the profile questions, a preset number means something
	profilesDone bool
}

// answers in progress, so a crash can still print the preset number
var current *Answers

func (a *Answers) isNew() bool {
	return a.Kind == kindDefaults || a.Kind == kindCustomize || a.Kind == kindServer
}

// user that ends up owning the flake
func (a *Answers) owner() string {
	if a.Kind == kindServer {
		return a.ServerUser
	}
	return a.Username
}

func answersFile() string {
	return filepath.Join(workDir, "answers.json")
}

func saveAnswers(a *Answers) error {
	data, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(answersFile(), data, 0o600)
}

func loadAnswers(path string) (*Answers, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var a Answers
	if err := json.Unmarshal(data, &a); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if a.Version != answersVersion {
		return nil, fmt.Errorf("%s is from a different llin version", path)
	}
	// non-interactive runs still need real hardware info
	if a.Hardware.CPU == "" && a.Hardware.RAMGiB == 0 {
		a.Hardware = detectHardware()
	}
	return &a, nil
}

// steps that already finished, so a retry can skip them
type progress map[string]bool

func progressFile() string {
	return filepath.Join(workDir, "progress.json")
}

func (p progress) mark(step string) {
	p[step] = true
	if data, err := json.Marshal(p); err == nil {
		_ = os.WriteFile(progressFile(), data, 0o600)
	}
}

func loadProgress() progress {
	prog := progress{}
	if data, err := os.ReadFile(progressFile()); err == nil {
		_ = json.Unmarshal(data, &prog)
	}

	// the disk step only counts if it's still mounted
	if prog["disk"] && !isMounted(mnt) {
		return progress{}
	}
	return prog
}

func maybeResume() (*Answers, progress, error) {
	if !exists(answersFile()) {
		return nil, progress{}, nil
	}

	a, err := loadAnswers(answersFile())
	if err != nil {
		logf("ignoring old answers: %v", err)
		return nil, progress{}, nil
	}
	prog := loadProgress()

	resume, err := confirm(
		fmt.Sprintf("Found an unfinished install for %s. Continue where it stopped?", a.Hostname),
		"No starts over with the questions.",
		true,
	)
	if err != nil {
		return nil, nil, err
	}
	if !resume {
		_ = os.Remove(answersFile())
		_ = os.Remove(progressFile())
		return nil, progress{}, nil
	}
	return a, prog, nil
}

// preset numbers: "<version>-<number>".
// only choices go in, hardware is re-detected and passwords re-asked.
// bits: 0-1 kind, 2-6 profiles, 7-14 swap GiB, 15 swap was asked, 16 app store, 17 binaries.
// new stuff only ever goes on the end, so old numbers keep working

var seedKinds = []string{kindDefaults, kindCustomize, kindServer}

func encodeSeed(a *Answers) string {
	kind := 0
	for i, k := range seedKinds {
		if k == a.Kind {
			kind = i
		}
	}

	var bits int
	for i, on := range []bool{a.Profiles.Graphical, a.Profiles.Workstation, a.Profiles.Gaming, a.Profiles.Laptop, a.Profiles.Virtualisation} {
		if on {
			bits |= 1 << i
		}
	}

	swap := 0
	if a.Disk.SwapAsked {
		swap = min(a.Disk.SwapGiB, 255) | 1<<8
	}
	extras := 0
	if a.Profiles.AppStore {
		extras |= 1
	}
	if a.Profiles.Binaries {
		extras |= 2
	}
	return fmt.Sprintf("%d-%d", answersVersion, kind|bits<<2|swap<<7|extras<<16)
}

func decodeSeed(s string, a *Answers) error {
	ver, num, ok := strings.Cut(strings.TrimSpace(s), "-")
	if !ok {
		return errors.New("looks like 1-12345")
	}
	if v, err := strconv.Atoi(ver); err != nil || v != answersVersion {
		return errors.New("that preset is from a different llin version, sorry")
	}
	n, err := strconv.Atoi(num)
	if err != nil || n < 0 {
		return errors.New("looks like 1-12345")
	}

	kind := n & 0b11
	if kind >= len(seedKinds) {
		return errors.New("that's not a preset number")
	}
	a.Kind = seedKinds[kind]

	bits := n >> 2 & 0b11111
	a.Profiles.Graphical = bits&1 != 0
	a.Profiles.Workstation = bits&2 != 0
	a.Profiles.Gaming = bits&4 != 0
	a.Profiles.Laptop = bits&8 != 0
	a.Profiles.Virtualisation = bits&16 != 0
	a.Disk.SwapGiB = n >> 7 & 0xff
	a.Disk.SwapAsked = n>>15&1 != 0
	a.Profiles.AppStore = n>>16&1 != 0
	a.Profiles.Binaries = n>>17&1 != 0
	return nil
}

func askSeed(a *Answers) error {
	var s string
	if err := fields(huh.NewInput().
		Title("Enter preset number").
		Description("The one llin showed you last time, like 1-12345").
		Validate(func(s string) error { return decodeSeed(s, &Answers{}) }).
		Value(&s)); err != nil {
		return err
	}
	if err := decodeSeed(s, a); err != nil {
		return err
	}
	picked("preset", s+" ("+kindNames[a.Kind]+")")
	return nil
}

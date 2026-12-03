package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/huh"
)

func ask() (*Answers, error) {
	a := &Answers{Version: answersVersion}
	current = a

	_ = spin("Looking at your hardware", func() error {
		a.Hardware = detectHardware()
		return nil
	})
	say("%s", a.Hardware.describe())
	for _, m := range a.Hardware.Monitors {
		say("Screen: %s", m.describe())
	}

	fromSeed, err := askKind(a)
	if err != nil || a.Kind == kindRepair {
		return a, err
	}

	if !fromSeed {
		if err := askProfile(a); err != nil {
			return nil, err
		}
	} else {
		a.Profiles.QemuGuest = a.Hardware.qemuGuest()
		if a.Kind == kindServer {
			a.Profiles.Headless, a.Profiles.Server = true, true
		}
		picked("profiles", a.Profiles.list())
	}
	a.profilesDone = true

	if err := askIdentity(a); err != nil {
		return nil, err
	}
	if a.Kind != kindExisting && a.Kind != kindServer {
		if err := askLocale(a); err != nil {
			return nil, err
		}
	}
	if err := askDisk(a); err != nil {
		return nil, err
	}
	// presets made before the swap question don't know the answer
	if !fromSeed || !a.Disk.SwapAsked {
		if err := askSwap(a); err != nil {
			return nil, err
		}
	}

	return a, review(a)
}

var kindNames = map[string]string{
	kindDefaults:  "Sensible defaults",
	kindCustomize: "Customized",
	kindServer:    "Server",
	kindExisting:  "Existing machine from the config",
	kindRepair:    "Repair boot",
}

func askKind(a *Answers) (fromSeed bool, err error) {
	type item struct{ name, hint, value string }
	items := []item{
		{"Sensible defaults", "everything set up, like mine", kindDefaults},
		{"Customize", "pick what you want", kindCustomize},
		{"Enter preset number", "from a previous attempt", "seed"},
	}
	if len(existingHosts()) > 0 {
		items = append(items, item{"Existing machine", "", kindExisting})
	}
	items = append(items,
		item{"Server", "", kindServer},
		item{"Repair boot", "Windows (or something) ate my boot menu", kindRepair},
	)

	width := 0
	for _, it := range items {
		width = max(width, len(it.name))
	}
	opts := make([]huh.Option[string], 0, len(items))
	for _, it := range items {
		label := it.name
		if it.hint != "" {
			label = fmt.Sprintf("%-*s · %s", width, it.name, it.hint)
		}
		opts = append(opts, huh.NewOption(label, it.value))
	}

	kind, err := choose("What are we doing?",
		fmt.Sprintf("A desktop needs about %d GiB of disk space, more is better.", recommendedGiB),
		opts...)
	if err != nil {
		return false, err
	}

	if kind == "seed" {
		return true, askSeed(a)
	}
	a.Kind = kind
	picked("setup", kindNames[kind])
	return false, nil
}

func askProfile(a *Answers) error {
	hw := a.Hardware
	p := &a.Profiles

	switch a.Kind {
	case kindExisting:
		return askExisting(a)

	case kindDefaults:
		*p = Profiles{
			Graphical:   true,
			Workstation: true,
			Gaming:      true,
			Laptop:      hw.Laptop,
			QemuGuest:   hw.qemuGuest(),
		}

	case kindCustomize:
		p.Graphical = true
		p.Gaming, p.Workstation = true, true
		p.Laptop = hw.Laptop
		p.QemuGuest = hw.qemuGuest()

		if err := form(huh.NewGroup(
			huh.NewConfirm().
				Title("Do you want to play games?").
				Description("Steam, Minecraft, gaming optimizations").
				Value(&p.Gaming),
			huh.NewConfirm().
				Title("Do you want to code?").
				Description("docker, direnv, dev tools").
				Value(&p.Workstation),
			huh.NewConfirm().
				Title("Do you want to run virtual machines?").
				Description("Windows in a window and such").
				Value(&p.Virtualisation),
			huh.NewConfirm().
				Title("Is this a laptop?").
				Description("Battery and power tweaks. We guessed already.").
				Value(&p.Laptop),
			huh.NewConfirm().
				Title("Want an app store?").
				Description("Install apps by clicking, like on a phone. Discord, OBS and friends.").
				Value(&p.AppStore),
			huh.NewConfirm().
				Title("Run programs downloaded from websites?").
				Description("AppImages and such. Most things install better the normal way, so usually no.").
				Value(&p.Binaries),
		)); err != nil {
			return err
		}

	case kindServer:
		*p = Profiles{Headless: true, Server: true, QemuGuest: hw.qemuGuest()}
	}

	picked("profiles", p.list())
	return nil
}

func askExisting(a *Answers) error {
	hosts := existingHosts()
	opts := make([]huh.Option[string], 0, len(hosts))
	for _, h := range hosts {
		opts = append(opts, huh.NewOption(h, h))
	}

	host, err := choose("Which machine is this?", "", opts...)
	if err != nil {
		return err
	}
	a.Hostname = host
	picked("machine", host)

	restore, err := choose("SSH and age keys",
		"Only matters if this machine decrypts secrets or others know its ssh fingerprint.",
		huh.NewOption("Skip (I don't know what a key is)", false),
		huh.NewOption("Restore SSH and age keys", true),
	)
	if err != nil {
		return err
	}
	if !restore {
		a.KeysDir = ""
		picked("keys", "fresh ones")
		return nil
	}

	a.KeysDir = "/root/keys"
	if err := fields(huh.NewInput().
		Title("Folder with the keys").
		Description("ssh_host_* and/or key.txt (age). scp them over or mount a USB stick.").
		Validate(func(s string) error {
			if !exists(s) {
				return errors.New("that folder doesn't exist")
			}
			return nil
		}).
		Value(&a.KeysDir)); err != nil {
		return err
	}
	picked("keys", "restore from "+a.KeysDir)
	return nil
}

var usernameRe = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

var reservedUsers = map[string]bool{
	"root": true, "nixos": true, "nobody": true, "daemon": true, "bin": true,
	"sys": true, "sshd": true, "messagebus": true, "admin": true,
}

func askIdentity(a *Answers) error {
	switch a.Kind {
	case kindExisting:
		return nil
	case kindServer:
		return askServerUser(a)
	}

	taken := map[string]bool{}
	for _, u := range repoUsers() {
		taken[u] = true
	}

	var pw, pw2 string
	if err := form(huh.NewGroup(
		huh.NewInput().
			Title("Pick a username").
			Description("Lowercase, no spaces. This is what you log in with.").
			Validate(func(s string) error {
				switch {
				case !usernameRe.MatchString(s):
					return errors.New("lowercase letters, numbers, - and _ only")
				case reservedUsers[s] || taken[s]:
					return errors.New("that one's taken, sorry")
				}
				return nil
			}).
			Value(&a.Username),
		huh.NewInput().
			Title("Password").
			EchoMode(huh.EchoModePassword).
			Validate(func(s string) error {
				if s == "" {
					return errors.New("you need a password")
				}
				return nil
			}).
			Value(&pw),
		huh.NewInput().
			Title("Password again").
			EchoMode(huh.EchoModePassword).
			Validate(func(s string) error {
				if s != pw {
					return errors.New("passwords don't match")
				}
				return nil
			}).
			Value(&pw2),
	)); err != nil {
		return err
	}

	hash, err := hashPassword(pw)
	if err != nil {
		return err
	}
	a.PasswordHash = hash
	picked("user", a.Username)

	if a.Hostname == "" {
		a.Hostname = a.Username + "-pc"
	}
	return askHostname(a)
}

func askHostname(a *Answers) error {
	if err := fields(huh.NewInput().
		Title("Name this computer").
		Description("Other devices on your network see this. Anything goes.").
		Validate(func(s string) error {
			if sanitizeHostname(s) == "" {
				return errors.New("needs at least one letter or number")
			}
			return nil
		}).
		Value(&a.Hostname)); err != nil {
		return err
	}
	a.Hostname = sanitizeHostname(a.Hostname)
	picked("computer name", a.Hostname)
	return nil
}

// "Dick-a-Nator 3000!" → "dick-a-nator-3000"
func sanitizeHostname(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 63 {
		out = strings.TrimRight(out[:63], "-")
	}
	return out
}

func hashPassword(pw string) (string, error) {
	out, err := cmd{name: "mkpasswd", args: []string{"-m", "yescrypt", "-s"}, stdin: pw + "\n"}.output()
	if err != nil {
		return "", err
	}
	return out, nil
}

func (c cmd) output() (string, error) {
	var buf strings.Builder
	err := c.exec(&buf)
	return strings.TrimSpace(buf.String()), err
}

func askServerUser(a *Answers) error {
	users, err := serverUsers()
	if err != nil {
		return err
	}
	if len(users) == 0 {
		return errors.New("no users with ssh keys in the config, add one to users/ first")
	}

	opts := make([]huh.Option[string], 0, len(users))
	for _, u := range users {
		opts = append(opts, huh.NewOption(u, u))
	}
	if a.ServerUser, err = choose("Who logs in?", "Users from the config that have ssh keys.", opts...); err != nil {
		return err
	}
	picked("user", a.ServerUser)

	a.Network = staticNet
	return askHostname(a)
}

var keyboards = []struct{ code, name string }{
	{"us", "English (US)"},
	{"gb", "English (UK)"},
	{"de", "German"},
	{"fr", "French"},
	{"es", "Spanish"},
	{"it", "Italian"},
	{"pt", "Portuguese"},
	{"br", "Portuguese (Brazil)"},
	{"pl", "Polish"},
	{"cz", "Czech"},
	{"sk", "Slovak"},
	{"hu", "Hungarian"},
	{"ro", "Romanian"},
	{"se", "Swedish"},
	{"no", "Norwegian"},
	{"dk", "Danish"},
	{"fi", "Finnish"},
	{"nl", "Dutch"},
	{"tr", "Turkish"},
	{"ru", "Russian"},
	{"ua", "Ukrainian"},
	{"by", "Belarusian"},
	{"bg", "Bulgarian"},
	{"rs", "Serbian"},
	{"gr", "Greek"},
	{"il", "Hebrew"},
	{"ara", "Arabic"},
	{"jp", "Japanese"},
	{"kr", "Korean"},
}

// can't type commands on these, so they get us as the first layout
var nonLatin = map[string]bool{
	"ru": true, "ua": true, "by": true, "bg": true, "rs": true, "gr": true, "il": true, "ara": true,
}

func askLocale(a *Answers) error {
	kb := "us"
	opts := make([]huh.Option[string], 0, len(keyboards))
	for _, k := range keyboards {
		opts = append(opts, huh.NewOption(k.name, k.code))
	}

	if a.TimeZone == "" {
		a.TimeZone = guessTimeZone()
	}
	zones := timeZones()
	zoneOpts := make([]huh.Option[string], 0, len(zones))
	for _, z := range zones {
		zoneOpts = append(zoneOpts, huh.NewOption(z, z))
	}

	if err := form(huh.NewGroup(
		huh.NewSelect[string]().
			Title("Keyboard layout").
			Options(opts...).
			Height(8).
			Value(&kb),
		huh.NewSelect[string]().
			Title("Time zone").
			Description("Guessed from your connection. Type / to search.").
			Options(zoneOpts...).
			Height(8).
			Value(&a.TimeZone),
	)); err != nil {
		return err
	}

	a.Keyboard = kb
	if nonLatin[kb] {
		a.Keyboard = "us," + kb
	}
	picked("keyboard", a.Keyboard)
	picked("time zone", a.TimeZone)
	return nil
}

// note: sends your ip to ipapi.co (or ipwho.is), nothing else. falls back to utc.
func guessTimeZone() string {
	sources := []struct {
		url  string
		json bool
	}{
		{"https://ipapi.co/timezone", false},
		{"https://ipwho.is/?fields=timezone.id", true},
	}

	for _, s := range sources {
		tz, err := fetchTimeZone(s.url, s.json)
		if err == nil && tz != "" && exists("/etc/zoneinfo/"+tz) {
			return tz
		}
		logf("time zone guess from %s: %q %v", s.url, tz, err)
	}
	return "UTC"
}

func fetchTimeZone(url string, isJSON bool) (string, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	// ipapi.co rate limits go's default user agent into oblivion
	req.Header.Set("User-Agent", "llin (ceirios installer)")

	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	b, err := io.ReadAll(io.LimitReader(resp.Body, 256))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}

	if !isJSON {
		return strings.TrimSpace(string(b)), nil
	}
	var res struct {
		TimeZone struct {
			ID string `json:"id"`
		} `json:"timezone"`
	}
	err = json.Unmarshal(b, &res)
	return res.TimeZone.ID, err
}

func timeZones() []string {
	zones := []string{"UTC"}
	f, err := os.Open("/etc/zoneinfo/zone1970.tab")
	if err != nil {
		return zones
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") {
			continue
		}
		if cols := strings.Split(line, "\t"); len(cols) >= 3 {
			zones = append(zones, cols[2])
		}
	}
	sort.Strings(zones[1:])
	return zones
}

func askDisk(a *Answers) error {
	showDisks := true
	for {
		disks, err := listDisks()
		if err != nil {
			return err
		}
		if len(disks) == 0 {
			return errors.New("no disks to install to")
		}

		if showDisks {
			section("Disks")
			for _, d := range disks {
				say("%s", d.title())
				say("  %s", greyText.Render(d.contents()))
			}
			showDisks = false
		}

		modes := []huh.Option[string]{
			huh.NewOption("NUKE THE ENTIRE HARD DRIVE and install there", "nuke"),
		}
		if a.Hardware.UEFI {
			modes = append(modes, huh.NewOption("PLEASE DON'T, I wanna select partitions myself", "manual"))
		}
		modes = append(modes, huh.NewOption("Open cfdisk (advanced)", "cfdisk"))

		desc := "Dual booting with Windows? Pick the second one."
		if !a.Hardware.UEFI {
			desc = "Picking partitions yourself needs a UEFI machine, this one is BIOS."
		}
		if a.Disk.Mode, err = choose("Where do we install?", desc, modes...); err != nil {
			return err
		}

		switch a.Disk.Mode {
		case "nuke":
			return askNuke(a, disks)
		case "cfdisk":
			if err := runCfdisk(disks); err != nil {
				return err
			}
			showDisks = true
			continue
		}

		err = askManual(a, disks)
		var back retryable
		if !errors.As(err, &back) {
			return err
		}
		for i, l := range strings.Split(back.msg, "\n") {
			if i == 0 {
				warn("%s", l)
			} else {
				say("%s", l)
			}
		}
	}
}

// a dead end in the questions: say why and go back instead of quitting
type retryable struct{ msg string }

func (r retryable) Error() string { return r.msg }

// note: cfdisk writes to the disk right away, it's the one exception to "nothing before the review"
func runCfdisk(disks []BlockDev) error {
	opts := make([]huh.Option[string], 0, len(disks))
	for _, d := range disks {
		opts = append(opts, huh.NewOption(d.title(), d.Path))
	}
	disk, err := choose("Which disk?",
		"cfdisk changes partitions, not what's in them: shrinking one with files on it breaks them.\n"+
			"Changes happen as soon as you hit Write. Quit leaves the disk alone.", opts...)
	if err != nil {
		return err
	}

	logf("$ cfdisk %s", disk)
	c := exec.Command("cfdisk", disk)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		warn("cfdisk exited with %v", err)
	}
	refresh(disk)
	return nil
}

func askNuke(a *Answers, disks []BlockDev) error {
	opts := make([]huh.Option[string], 0, len(disks))
	for _, d := range disks {
		opts = append(opts, huh.NewOption(d.title(), d.Path))
	}

	var err error
	if a.Disk.Disk, err = choose("Which disk gets wiped?", "Everything on it will be gone.", opts...); err != nil {
		return err
	}
	picked("disk", "wipe "+a.Disk.Disk)

	for _, d := range disks {
		if d.Path == a.Disk.Disk && d.Size < recommendedGiB*gib {
			warn("%s is %s, %d GiB is recommended. It might fill up fast.", d.Path, human(d.Size), recommendedGiB)
		}
	}
	return nil
}

// the system needs some room, plus a boot partition next to it
const minSystem = 10 * gib

// erase (optional) → where the system goes → boot → /home
func askManual(a *Answers, disks []BlockDev) error {
	p := &a.Disk
	p.Erase = nil
	p.Boot, p.Root, p.Home = Target{}, Target{}, Target{}

	if err := askErase(p, disks); err != nil {
		return err
	}
	erased := map[string]bool{}
	for _, e := range p.Erase {
		erased[e] = true
	}

	// system
	var rootOpts []huh.Option[Target]
	for _, d := range disks {
		free := freeSpaceWithout(d, erased)
		if free < minSystem+gib {
			continue
		}
		label := fmt.Sprintf("Use the free space on %s (%s)", d.title(), human(free))
		if len(d.Children) == 0 || len(d.Children) == countErased(d, erased) {
			label = "Use this empty disk: " + d.title()
		}
		rootOpts = append(rootOpts, huh.NewOption(label, Target{Action: "create", Disk: d.Path}))
	}
	for _, d := range disks {
		for _, c := range d.Children {
			if !erased[c.Path] && c.FSType == "btrfs" && hasSubvols(c.Path, "@", "@home") {
				rootOpts = append(rootOpts, huh.NewOption(
					"Reinstall, keep my files: "+c.describe(),
					Target{Action: "keep", Path: c.Path}))
			}
		}
	}
	if len(rootOpts) == 0 {
		return retryable{fmt.Sprintf("No room for the system, it needs about %d GiB.\n"+
			"Erase a partition to make room, or pick NUKE.", minSystem/gib)}
	}

	var err error
	if p.Root, err = chooseOrSkip("system", "Where does Ceirios go?",
		fmt.Sprintf("%d GiB recommended.", recommendedGiB), rootOpts...); err != nil {
		return err
	}
	rootDisk := p.Root.Disk
	if rootDisk == "" {
		rootDisk = diskOf(disks, p.Root.Path)
	}

	// boot
	var bootOpts []huh.Option[Target]
	if p.Root.Action == "create" {
		bootOpts = append(bootOpts, huh.NewOption("New 1 GiB boot partition next to the system", Target{Action: "create", Disk: rootDisk}))
	} else {
		for _, d := range disks {
			if freeSpaceWithout(d, erased) >= gib {
				bootOpts = append(bootOpts, huh.NewOption("New 1 GiB boot partition on "+d.title(), Target{Action: "create", Disk: d.Path}))
			}
		}
	}
	for _, d := range disks {
		for _, c := range d.Children {
			if !erased[c.Path] && c.PartType == espGUID && c.FSType == "vfat" && !isWindowsESP(c) {
				bootOpts = append(bootOpts, huh.NewOption("Use the existing one: "+c.describe(), Target{Action: "use", Path: c.Path}))
			}
		}
	}
	if len(bootOpts) == 0 {
		return retryable{"No room for a boot partition, it needs 1 GiB.\n" +
			"Erase a partition to make room, or pick NUKE."}
	}
	if p.Boot, err = chooseOrSkip("boot", "Boot partition",
		"Linux gets its own, Windows' one is never touched.", bootOpts...); err != nil {
		return err
	}

	// home
	homeOpts := []huh.Option[Target]{
		huh.NewOption("Keep /home with the system (recommended)", Target{Action: "none"}),
	}
	// sharing the system's free space means asking how big the system gets
	splitFree := int64(0)
	if p.Root.Action == "create" {
		splitFree = freeSpaceWithout(diskByPath(disks, rootDisk), erased)
		if p.Boot.Action == "create" && p.Boot.Disk == rootDisk {
			splitFree -= gib
		}
		if splitFree >= 2*minSystem {
			homeOpts = append(homeOpts, huh.NewOption(
				fmt.Sprintf("Split the free space: system first, /home gets the rest (%s)", human(splitFree)),
				Target{Action: "split", Disk: rootDisk}))
		}
	}
	for _, d := range disks {
		// the system takes all of the free space on its own disk
		if p.Root.Action == "create" && d.Path == rootDisk {
			continue
		}
		free := freeSpaceWithout(d, erased)
		if p.Boot.Action == "create" && p.Boot.Disk == d.Path {
			free -= gib
		}
		if free >= minSystem {
			homeOpts = append(homeOpts, huh.NewOption(
				fmt.Sprintf("New /home partition in the free space on %s (%s)", d.title(), human(free)),
				Target{Action: "create", Disk: d.Path}))
		}
	}
	for _, d := range disks {
		for _, c := range d.Children {
			if erased[c.Path] || c.Path == p.Boot.Path || c.Path == p.Root.Path ||
				c.PartType == espGUID || c.PartType == biosBootGUID || c.FSType == "swap" {
				continue
			}
			if c.FSType != "" && c.FSType != "ntfs" {
				homeOpts = append(homeOpts, huh.NewOption("Use as /home, keep files: "+c.describe(), Target{Action: "keep", Path: c.Path}))
			}
			label := "ERASE and use as /home: " + c.describe()
			if c.FSType == "" {
				label = "Use as /home (empty, gets formatted): " + c.describe()
			}
			homeOpts = append(homeOpts, huh.NewOption(label, Target{Action: "format", Path: c.Path}))
		}
	}

	if len(homeOpts) == 1 {
		warn("No space for a separate /home")
		say("/home and the system share a partition.")
		p.Home = homeOpts[0].Value
		return nil
	}
	p.RootGiB = 0
	if p.Home, err = chooseOrSkip("home", "Separate /home?",
		"For people that like their files on their own partition or disk.", homeOpts...); err != nil {
		return err
	}
	if p.Home.Action == "split" {
		return askSplit(p, splitFree)
	}
	return nil
}

func askSplit(p *DiskPlan, free int64) error {
	lo, hi := int(minSystem/gib), int((free-minSystem)/gib)
	size := strconv.Itoa(min(max(recommendedGiB, lo), hi))

	if err := fields(huh.NewInput().
		Title("How big is the system partition? (GiB)").
		Description(fmt.Sprintf("%s to split. %d GiB recommended, /home gets everything else.", human(free), recommendedGiB)).
		Validate(func(s string) error {
			if n, err := strconv.Atoi(s); err != nil || n < lo || n > hi {
				return fmt.Errorf("a number from %d to %d", lo, hi)
			}
			return nil
		}).
		Value(&size)); err != nil {
		return err
	}

	p.RootGiB, _ = strconv.Atoi(size)
	picked("system size", fmt.Sprintf("%d GiB, /home gets about %s", p.RootGiB, human(free-int64(p.RootGiB)*gib)))
	return nil
}

func diskByPath(disks []BlockDev, path string) BlockDev {
	for _, d := range disks {
		if d.Path == path {
			return d
		}
	}
	return BlockDev{}
}

func askErase(p *DiskPlan, disks []BlockDev) error {
	var opts []huh.Option[string]
	for _, d := range disks {
		// note: sgdisk would turn an mbr disk into gpt, those only get nuked
		if d.PTType != "gpt" {
			continue
		}
		win := hasWindows(d)
		for _, c := range d.Children {
			if isWindowsESP(c) || c.PartType == biosBootGUID {
				continue
			}
			label := c.describe()
			if c.FSType == "ntfs" && win {
				label += " (Windows!)"
			}
			opts = append(opts, huh.NewOption(label, c.Path))
		}
	}
	if len(opts) == 0 {
		return nil
	}

	if err := fields(huh.NewMultiSelect[string]().
		Title("Erase anything first?").
		Description("Picked partitions get deleted, their space goes to Ceirios. Pick nothing to keep everything.\n" +
			"space picks, enter continues").
		Options(opts...).
		Value(&p.Erase)); err != nil {
		return err
	}

	if len(p.Erase) > 0 {
		picked("erase", strings.Join(p.Erase, ", "))
	}
	return nil
}

func countErased(d BlockDev, erased map[string]bool) int {
	n := 0
	for _, c := range d.Children {
		if erased[c.Path] {
			n++
		}
	}
	return n
}

func diskOf(disks []BlockDev, part string) string {
	for _, d := range disks {
		for _, c := range d.Children {
			if c.Path == part {
				return d.Path
			}
		}
	}
	return ""
}
func hasSubvols(dev string, want ...string) bool {
	have := map[string]bool{}
	for _, s := range btrfsSubvols(dev) {
		have[s] = true
	}
	for _, w := range want {
		if !have[w] {
			return false
		}
	}
	return true
}

func askSwap(a *Answers) error {
	rec := min(a.Hardware.RAMGiB, 16)
	if rec == 0 {
		rec = 8
	}

	choice, err := choose("Swap?",
		"Swap is like having more RAM at the cost of some disk space and a bit of CPU. "+
			"Keeps things from crashing when memory runs out.",
		huh.NewOption(fmt.Sprintf("Yes, %d GiB (recommended)", rec), "rec"),
		huh.NewOption("Yes, let me pick the size", "custom"),
		huh.NewOption("No swap", "none"),
	)
	if err != nil {
		return err
	}

	switch choice {
	case "rec":
		a.Disk.SwapGiB = rec
	case "none":
		a.Disk.SwapGiB = 0
	case "custom":
		size := strconv.Itoa(rec)
		if err := fields(huh.NewInput().
			Title("Swap size in GiB").
			Validate(func(s string) error {
				if n, err := strconv.Atoi(s); err != nil || n < 1 || n > 255 {
					return errors.New("a number from 1 to 255")
				}
				return nil
			}).
			Value(&size)); err != nil {
			return err
		}
		a.Disk.SwapGiB, _ = strconv.Atoi(size)
	}

	a.Disk.SwapAsked = true
	if a.Disk.SwapGiB > 0 {
		picked("swap", fmt.Sprintf("%d GiB", a.Disk.SwapGiB))
	} else {
		picked("swap", "none")
	}
	return nil
}

func review(a *Answers) error {
	for {
		section("Review")
		for _, l := range summary(a) {
			say("%s", l)
		}

		choice, err := choose("Look right?", "Nothing has been touched yet.",
			huh.NewOption("Install", "install"),
			huh.NewOption("Change something", "change"),
			huh.NewOption("Quit", "quit"),
		)
		if err != nil {
			return err
		}

		switch choice {
		case "quit":
			return huh.ErrUserAborted

		case "install":
			if erased := erasing(a); len(erased) > 0 {
				ok, err := confirm("Last chance. Erase this?", strings.Join(erased, "\n")+"\n\nThis can't be undone.", false)
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
			}
			return saveAnswers(a)

		case "change":
			section("Changes")
			if err := change(a); err != nil {
				return err
			}
		}
	}
}

func change(a *Answers) error {
	opts := []huh.Option[string]{huh.NewOption("Setup / profiles", "profile")}
	if a.Kind != kindExisting {
		opts = append(opts, huh.NewOption("User & computer name", "identity"))
	}
	if a.Kind != kindExisting && a.Kind != kindServer {
		opts = append(opts, huh.NewOption("Keyboard & time zone", "locale"))
	}
	opts = append(opts,
		huh.NewOption("Disk", "disk"),
		huh.NewOption("Swap", "swap"),
	)

	what, err := choose("What do you want to change?", "", opts...)
	if err != nil {
		return err
	}

	switch what {
	case "profile":
		old := a.Kind
		fromSeed, err := askKind(a)
		if err != nil {
			return err
		}
		if a.Kind == kindRepair {
			a.Kind = old
			return nil
		}
		if !fromSeed {
			if err := askProfile(a); err != nil {
				return err
			}
		}
		// switching between desktop and server needs a different user
		if old != a.Kind && (old == kindServer || a.Kind == kindServer || old == kindExisting) {
			if err := askIdentity(a); err != nil {
				return err
			}
		}
		if (a.Kind == kindDefaults || a.Kind == kindCustomize) && a.Keyboard == "" {
			return askLocale(a)
		}
	case "identity":
		return askIdentity(a)
	case "locale":
		return askLocale(a)
	case "disk":
		return askDisk(a)
	case "swap":
		return askSwap(a)
	}
	return nil
}

// what's about to be gone, the way a human would recognize it
func erasing(a *Answers) []string {
	if a.Disk.Mode == "nuke" {
		if d, err := findDisk(a.Disk.Disk); err == nil {
			return []string{"EVERYTHING on " + d.title(), d.contents()}
		}
		return []string{"EVERYTHING on " + a.Disk.Disk}
	}

	paths := append([]string(nil), a.Disk.Erase...)
	if a.Disk.Home.Action == "format" {
		paths = append(paths, a.Disk.Home.Path)
	}

	disks, _ := listDisks()
	var out []string
	for _, path := range paths {
		label := path
		for _, d := range disks {
			for _, c := range d.Children {
				if c.Path != path {
					continue
				}
				label = c.describe()
				if c.FSType == "ntfs" && hasWindows(d) {
					label += " (Windows!)"
				}
			}
		}
		out = append(out, label)
	}
	return out
}

func summary(a *Answers) []string {
	lines := []string{"Setup:    " + kindNames[a.Kind]}
	if a.Kind != kindExisting {
		lines = append(lines, "Profiles: "+a.Profiles.list())
	}
	lines = append(lines, "Machine:  "+a.Hostname, "          "+a.Hardware.describe())

	if a.Kind == kindDefaults || a.Kind == kindCustomize {
		for i, m := range a.Hardware.Monitors {
			label := "          "
			if i == 0 {
				label = "Screens:  "
			}
			lines = append(lines, label+m.describe())
		}
	}

	switch a.Kind {
	case kindExisting:
		if a.KeysDir != "" {
			lines = append(lines, "Keys:     restore from "+a.KeysDir)
		} else {
			lines = append(lines, "Keys:     fresh ones")
		}
	case kindServer:
		lines = append(lines, "User:     "+a.ServerUser)
		if a.Network != nil {
			lines = append(lines, fmt.Sprintf("Network:  %s/%d via %s on %s", a.Network.IP, a.Network.Prefix, a.Network.Gateway, a.Network.Interface))
		}
	default:
		lines = append(lines,
			"User:     "+a.Username,
			"Keyboard: "+a.Keyboard+" · "+a.TimeZone,
		)
	}

	lines = append(lines, diskSummary(a)...)

	if a.Disk.SwapGiB > 0 {
		lines = append(lines, fmt.Sprintf("Swap:     %d GiB swapfile", a.Disk.SwapGiB))
	} else {
		lines = append(lines, "Swap:     none")
	}

	if a.isNew() {
		lines = append(lines, "Config:   /home/"+a.owner()+"/dev/dotfiles")
	}
	return lines
}

func diskSummary(a *Answers) []string {
	p := a.Disk
	if p.Mode == "nuke" {
		d, err := findDisk(p.Disk)
		if err != nil {
			return []string{"Disk:     WIPE " + p.Disk}
		}
		return []string{
			"Disk:     WIPE " + d.title(),
			"          " + d.contents(),
			"          → 1 GiB boot + btrfs for everything else",
		}
	}

	var lines []string
	if len(p.Erase) > 0 {
		lines = append(lines, "Erase:    "+strings.Join(p.Erase, ", "))
	}
	switch p.Root.Action {
	case "keep":
		lines = append(lines, "System:   reinstall on "+p.Root.Path+", keep files")
	case "create":
		if p.Home.Action == "split" {
			lines = append(lines, fmt.Sprintf("System:   %d GiB of the free space on %s", p.RootGiB, p.Root.Disk))
		} else {
			lines = append(lines, "System:   free space on "+p.Root.Disk)
		}
	}
	switch p.Boot.Action {
	case "use":
		lines = append(lines, "Boot:     use "+p.Boot.Path)
	case "create":
		lines = append(lines, "Boot:     new 1 GiB partition on "+p.Boot.Disk)
	}
	switch p.Home.Action {
	case "none":
		lines = append(lines, "Home:     with the system")
	case "keep":
		lines = append(lines, "Home:     "+p.Home.Path+", keep files")
	case "format":
		lines = append(lines, "Home:     ERASE "+p.Home.Path)
	case "create":
		lines = append(lines, "Home:     new partition on "+p.Home.Disk)
	case "split":
		lines = append(lines, "Home:     the rest of the free space on "+p.Home.Disk)
	}
	return lines
}

func (p Profiles) list() string {
	if on := p.names(); len(on) > 0 {
		return strings.Join(on, ", ")
	}
	return "none"
}

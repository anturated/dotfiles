package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/huh"
)

func ask() (*Answers, error) {
	a := &Answers{Version: answersVersion}

	say("Looking at your hardware...")
	a.Hardware = detectHardware()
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
	}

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
	if !fromSeed {
		if err := askSwap(a); err != nil {
			return nil, err
		}
	}

	return a, review(a)
}

func askKind(a *Answers) (fromSeed bool, err error) {
	opts := []huh.Option[string]{
		huh.NewOption("Sensible defaults  · everything set up, like mine", kindDefaults),
		huh.NewOption("Customize          · pick what you want", kindCustomize),
		huh.NewOption("Enter preset number · from a previous attempt", "seed"),
	}
	if len(existingHosts()) > 0 {
		opts = append(opts, huh.NewOption("Existing machine   · it's already in the config", kindExisting))
	}
	opts = append(opts,
		huh.NewOption("Server             · headless, ssh only", kindServer),
		huh.NewOption("Repair boot        · Windows (or something) ate my boot menu", kindRepair),
	)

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
				Description("Steam, Prism Launcher, gamemode and friends").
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
		)); err != nil {
			return err
		}

	case kindServer:
		*p = Profiles{Headless: true, Server: true, QemuGuest: hw.qemuGuest()}
	}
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

	restore, err := choose("SSH and age keys",
		"Only matters if this machine decrypts secrets or others know its ssh fingerprint.",
		huh.NewOption("Skip (I don't know what a key is)", false),
		huh.NewOption("Restore SSH and age keys", true),
	)
	if err != nil || !restore {
		a.KeysDir = ""
		return err
	}

	a.KeysDir = "/root/keys"
	return fields(huh.NewInput().
		Title("Folder with the keys").
		Description("ssh_host_* and/or key.txt (age). scp them over or mount a USB stick.").
		Validate(func(s string) error {
			if !exists(s) {
				return errors.New("that folder doesn't exist")
			}
			return nil
		}).
		Value(&a.KeysDir))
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
			Filtering(true).
			Height(8).
			Value(&a.TimeZone),
	)); err != nil {
		return err
	}

	a.Keyboard = kb
	if nonLatin[kb] {
		a.Keyboard = "us," + kb
	}
	return nil
}

// note: sends your ip to ipapi.co, nothing else. falls back to utc.
func guessTimeZone() string {
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("https://ipapi.co/timezone")
	if err != nil {
		return "UTC"
	}
	defer resp.Body.Close()

	b, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	tz := strings.TrimSpace(string(b))
	if err != nil || resp.StatusCode != http.StatusOK || !exists("/etc/zoneinfo/"+tz) {
		return "UTC"
	}
	return tz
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
	disks, err := listDisks()
	if err != nil {
		return err
	}
	if len(disks) == 0 {
		return errors.New("no disks to install to")
	}

	section("Disks")
	for _, d := range disks {
		say("%s", d.title())
		say("  %s", greyText.Render(d.contents()))
	}

	modes := []huh.Option[string]{
		huh.NewOption("NUKE THE ENTIRE HARD DRIVE and install there", "nuke"),
	}
	if a.Hardware.UEFI {
		modes = append(modes, huh.NewOption("PLEASE DON'T, I wanna select partitions myself", "manual"))
	}

	desc := "Dual booting with Windows? Pick the second one."
	if !a.Hardware.UEFI {
		desc = "Picking partitions yourself needs a UEFI machine, this one is BIOS."
	}
	if a.Disk.Mode, err = choose("Where do we install?", desc, modes...); err != nil {
		return err
	}

	if a.Disk.Mode == "nuke" {
		return askNuke(a, disks)
	}
	return askManual(a, disks)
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

	for _, d := range disks {
		if d.Path == a.Disk.Disk && d.Size < recommendedGiB*gib {
			warn("%s is %s, %d GiB is recommended. It might fill up fast.", d.Path, human(d.Size), recommendedGiB)
		}
	}
	return nil
}

func askManual(a *Answers, disks []BlockDev) error {
	p := &a.Disk

	// boot
	var bootOpts []huh.Option[Target]
	for _, d := range disks {
		for _, c := range d.Children {
			if c.PartType == espGUID && c.FSType == "vfat" && !isWindowsESP(c) {
				bootOpts = append(bootOpts, huh.NewOption("Use "+c.describe(), Target{Action: "use", Path: c.Path}))
			}
		}
	}
	for _, d := range disks {
		if free := freeSpace(d); free >= gib {
			bootOpts = append(bootOpts, huh.NewOption(
				fmt.Sprintf("Add a 1 GiB boot partition on %s (%s free)", d.title(), human(free)),
				Target{Action: "create", Disk: d.Path}))
		}
	}
	if len(bootOpts) == 0 {
		return errors.New("no room for a boot partition. Free up at least 1 GiB " +
			"(shrink Windows in Disk Management) or pick NUKE")
	}

	var err error
	if p.Boot, err = choose("Boot partition",
		"Linux gets its own, Windows' one is never touched.", bootOpts...); err != nil {
		return err
	}

	// root
	var rootOpts []huh.Option[Target]
	for _, d := range disks {
		free := freeSpace(d)
		if p.Boot.Action == "create" && p.Boot.Disk == d.Path {
			free -= gib
		}
		if free >= 10*gib {
			rootOpts = append(rootOpts, huh.NewOption(
				fmt.Sprintf("Use the free space on %s (%s)", d.title(), human(free)),
				Target{Action: "create", Disk: d.Path}))
		}
	}
	for _, d := range disks {
		for _, c := range d.Children {
			if c.FSType == "btrfs" && hasSubvols(c.Path, "@", "@home") {
				rootOpts = append(rootOpts, huh.NewOption(
					"Reinstall, keep my files: "+c.describe(),
					Target{Action: "keep", Path: c.Path}))
			}
		}
	}
	for _, d := range disks {
		for _, c := range d.Children {
			if c.Path == p.Boot.Path || c.PartType == espGUID || c.PartType == biosBootGUID {
				continue
			}
			rootOpts = append(rootOpts, huh.NewOption("ERASE "+c.describe(), Target{Action: "format", Path: c.Path}))
		}
	}
	if len(rootOpts) == 0 {
		return errors.New("nowhere to put the system. Free up some space or pick NUKE")
	}

	if p.Root, err = choose("Where does the system go?",
		fmt.Sprintf("%d GiB recommended. /home lives here too unless you pick otherwise.", recommendedGiB),
		rootOpts...); err != nil {
		return err
	}

	// home
	homeOpts := []huh.Option[Target]{
		huh.NewOption("Keep /home with the system (recommended)", Target{Action: "none"}),
	}
	for _, d := range disks {
		for _, c := range d.Children {
			if c.Path == p.Boot.Path || c.Path == p.Root.Path || c.PartType == espGUID || c.PartType == biosBootGUID {
				continue
			}
			if c.FSType != "" && c.FSType != "swap" && c.FSType != "ntfs" {
				homeOpts = append(homeOpts, huh.NewOption("Use as /home, keep files: "+c.describe(), Target{Action: "keep", Path: c.Path}))
			}
			homeOpts = append(homeOpts, huh.NewOption("ERASE and use as /home: "+c.describe(), Target{Action: "format", Path: c.Path}))
		}
	}

	p.Home, err = choose("Separate /home?", "For people that like their files on their own partition.", homeOpts...)
	return err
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
	return nil
}

func review(a *Answers) error {
	for {
		box("Review", summary(a)...)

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
				ok, err := confirm("Last chance. Erase "+strings.Join(erased, ", ")+"?", "This can't be undone.", false)
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
			}
			return saveAnswers(a)

		case "change":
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

func erasing(a *Answers) []string {
	var out []string
	if a.Disk.Mode == "nuke" {
		return []string{"ALL of " + a.Disk.Disk}
	}
	if a.Disk.Root.Action == "format" {
		out = append(out, a.Disk.Root.Path)
	}
	if a.Disk.Home.Action == "format" {
		out = append(out, a.Disk.Home.Path)
	}
	return out
}

func summary(a *Answers) []string {
	kinds := map[string]string{
		kindDefaults:  "Sensible defaults",
		kindCustomize: "Customized",
		kindServer:    "Server",
		kindExisting:  "Existing machine from the config",
	}

	lines := []string{"Setup:    " + kinds[a.Kind]}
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
	switch p.Boot.Action {
	case "use":
		lines = append(lines, "Boot:     use "+p.Boot.Path)
	case "create":
		lines = append(lines, "Boot:     new 1 GiB partition on "+p.Boot.Disk)
	}
	switch p.Root.Action {
	case "format":
		lines = append(lines, "System:   ERASE "+p.Root.Path)
	case "keep":
		lines = append(lines, "System:   reinstall on "+p.Root.Path+", keep files")
	case "create":
		lines = append(lines, "System:   free space on "+p.Root.Disk)
	}
	switch p.Home.Action {
	case "none":
		lines = append(lines, "Home:     with the system")
	case "keep":
		lines = append(lines, "Home:     "+p.Home.Path+", keep files")
	case "format":
		lines = append(lines, "Home:     ERASE "+p.Home.Path)
	}
	return lines
}

func (p Profiles) list() string {
	if on := p.names(); len(on) > 0 {
		return strings.Join(on, ", ")
	}
	return "none"
}

package main

import (
	"strings"
	"testing"
)

func TestSeedRoundTrip(t *testing.T) {
	in := &Answers{Kind: kindCustomize, Profiles: Profiles{Graphical: true, Gaming: true, Laptop: true, AppStore: true, Binaries: true}}
	in.Disk.SwapGiB = 16
	in.Disk.SwapAsked = true

	var out Answers
	if err := decodeSeed(encodeSeed(in), &out); err != nil {
		t.Fatal(err)
	}
	if out.Kind != in.Kind || out.Profiles != in.Profiles || out.Disk.SwapGiB != 16 || !out.Disk.SwapAsked {
		t.Fatalf("got %+v, want %+v", out, in)
	}

	// a preset from before the swap question still asks it
	in.Disk.SwapAsked = false
	out = Answers{}
	if err := decodeSeed(encodeSeed(in), &out); err != nil {
		t.Fatal(err)
	}
	if out.Disk.SwapAsked || out.Disk.SwapGiB != 0 {
		t.Fatalf("swap shouldn't count as asked: %+v", out.Disk)
	}

	for _, bad := range []string{"", "123", "2-5", "1-abc", "1-3"} {
		if decodeSeed(bad, &Answers{}) == nil {
			t.Errorf("%q should fail", bad)
		}
	}
}

func TestSanitizeHostname(t *testing.T) {
	for in, want := range map[string]string{
		"dick-a-nator3000":      "dick-a-nator3000",
		"Ivan's PC":             "ivan-s-pc",
		"  --hello--  ":         "hello",
		"!!!":                   "",
		strings.Repeat("a", 70): strings.Repeat("a", 63),
	} {
		if got := sanitizeHostname(in); got != want {
			t.Errorf("sanitizeHostname(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBusID(t *testing.T) {
	for in, want := range map[string]string{
		"0000:01:00.0": "1:0:0",
		"0000:0a:00.1": "10:0:1",
		"0000:c1:1f.7": "193:31:7",
		"garbage":      "",
	} {
		if got := busID(in); got != want {
			t.Errorf("busID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPickScale(t *testing.T) {
	cases := []struct {
		name string
		m    Monitor
		want float64
	}{
		{"15.6 1080p laptop", Monitor{Width: 1920, Height: 1080, WidthMM: 344, Internal: true}, 1},
		{"14 1080p laptop", Monitor{Width: 1920, Height: 1080, WidthMM: 309, Internal: true}, 1.25},
		// 1.5 doesn't divide 1440 cleanly for hyprland, so it lands on 1.25
		{"15.6 1440p laptop", Monitor{Width: 2560, Height: 1440, WidthMM: 344, Internal: true}, 1.25},
		{"16 2560x1600 laptop", Monitor{Width: 2560, Height: 1600, WidthMM: 345, Internal: true}, 1.25},
		{"27 1440p desktop", Monitor{Width: 2560, Height: 1440, WidthMM: 597}, 1},
		{"27 4k desktop", Monitor{Width: 3840, Height: 2160, WidthMM: 597}, 1.5},
		{"24 1080p desktop", Monitor{Width: 1920, Height: 1080, WidthMM: 527}, 1},
		{"tv with fake size", Monitor{Width: 3840, Height: 2160, WidthMM: 16}, 1},
	}
	for _, c := range cases {
		if got := pickScale(c.m); got != c.want {
			t.Errorf("%s: got %g, want %g", c.name, got, c.want)
		}
		if !cleanScale(c.m.Width, c.m.Height, pickScale(c.m)) {
			t.Errorf("%s: scale isn't clean", c.name)
		}
	}
}

func TestParseEDID(t *testing.T) {
	edid := make([]byte, 128)
	copy(edid, []byte{0x00, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x00})
	// 1920x1080@60, 148.5 MHz, 280 hblank, 45 vblank, 344x194 mm
	copy(edid[54:], []byte{0x02, 0x3a, 0x80, 0x18, 0x71, 0x38, 0x2d, 0x40, 0, 0, 0, 0, 0x58, 0xc2, 0x10, 0, 0, 0})

	m, ok := parseEDID(edid)
	if !ok {
		t.Fatal("didn't parse")
	}
	if m.Width != 1920 || m.Height != 1080 || m.Refresh != 60 || m.WidthMM != 344 || m.HeightMM != 194 {
		t.Fatalf("got %+v", m)
	}

	if _, ok := parseEDID(make([]byte, 128)); ok {
		t.Error("zeroes shouldn't parse")
	}
}

func TestSplitNmcli(t *testing.T) {
	got := splitNmcli(`My\:Wifi:82:WPA2`)
	if len(got) != 3 || got[0] != "My:Wifi" || got[1] != "82" || got[2] != "WPA2" {
		t.Fatalf("got %q", got)
	}
}

func TestFreeSpace(t *testing.T) {
	d := BlockDev{
		PTType: "gpt",
		LogSec: 512,
		Size:   100 * gib,
		Children: []BlockDev{
			{Start: 2048, Size: gib},
			{Start: 2048 + 2*gib/512, Size: 50 * gib},
		},
	}
	// 1 GiB gap after the first partition, ~47 GiB at the end
	if got := freeSpace(d); got < 46*gib || got > 48*gib {
		t.Fatalf("got %s", human(got))
	}

	d.PTType = "dos"
	if freeSpace(d) != 0 {
		t.Error("mbr disks shouldn't get new partitions")
	}

	empty := BlockDev{LogSec: 512, Size: 64 * gib}
	if got := freeSpace(empty); got < 63*gib {
		t.Errorf("empty disk should be all free, got %s", human(got))
	}
}

func TestRender(t *testing.T) {
	a := &Answers{
		Kind:         kindDefaults,
		Hostname:     "ivan-pc",
		Username:     "ivan",
		PasswordHash: "$y$hash",
		Keyboard:     "us,ru",
		TimeZone:     "Europe/Warsaw",
		Profiles:     Profiles{Graphical: true, Gaming: true, Laptop: true},
		Hardware: Hardware{
			UEFI: true, CPU: "amd", GPU: "nv-hybrid", BusPrimary: "6:0:0", BusDiscrete: "1:0:0",
			Monitors: []Monitor{{Name: "eDP-1", Width: 2560, Height: 1600, Refresh: 165, Scale: 1.25}},
		},
		Disk: DiskPlan{Mode: "nuke", Disk: "/dev/nvme0n1", SwapGiB: 16},
	}

	files, err := render(a, "27.05")
	if err != nil {
		t.Fatal(err)
	}

	machine := files["machines/ivan-pc/default.nix"]
	for _, want := range []string{
		`gaming.enable = true;`,
		`gpu = "nv-hybrid";`,
		`primary = "6:0:0";`,
		`refresh-rate = 165;`,
		`scale = 1.25;`,
		`keyboard.layouts = "us,ru";`,
		`users.ivan = {`,
		`stateVersion = "27.05";`,
		`swapDevices = [ { device = "/swap/swapfile"; } ];`,
		`"/home".options`,
	} {
		if !strings.Contains(machine, want) {
			t.Errorf("machine config is missing %q:\n%s", want, machine)
		}
	}

	if !strings.Contains(files["flake.nix"], `ceirios.lib.mkHost "ivan-pc"`) {
		t.Errorf("flake.nix:\n%s", files["flake.nix"])
	}
	if !strings.Contains(files["users/ivan.nix"], `hashedPassword = "$y$hash";`) {
		t.Errorf("users/ivan.nix:\n%s", files["users/ivan.nix"])
	}
	if !strings.Contains(files["users/default.nix"], "./ivan.nix") {
		t.Errorf("users/default.nix:\n%s", files["users/default.nix"])
	}
	if !strings.Contains(files["justfile"], `nixos-rebuild {{ action }}`) {
		t.Errorf("justfile:\n%s", files["justfile"])
	}
}

func TestFlakeInput(t *testing.T) {
	defer func(u, b string) { repoURL, repoBranch = u, b }(repoURL, repoBranch)

	if got := flakeInput(); got != "git+https://git.anturated.dev/anturated/dotfiles" {
		t.Errorf("default: %s", got)
	}

	repoURL, repoBranch = "/root/dotfiles", "dev-llin"
	if got := flakeInput(); got != "git+file:///root/dotfiles?ref=dev-llin" {
		t.Errorf("local branch: %s", got)
	}
}

func TestDropLines(t *testing.T) {
	var out strings.Builder
	d := &dropLines{out: &out, match: "DerivationReadError"}

	_, _ = d.Write([]byte("\x1b[2K\x1b[1Fstatus "))
	_, _ = d.Write([]byte("frame\n\x1b[2K\x1b[31;1mnix-output-monitor error: \x1b[0mDerivationReadError /nix/store/x.drv: nope\n"))
	_, _ = d.Write([]byte("\x1b[31;1mnix-output-mon"))
	_, _ = d.Write([]byte("itor error: \x1b[0mDerivationReadError /nix/store/y.drv: nope\nnext frame"))
	d.Flush()

	got := out.String()
	if strings.Contains(got, "DerivationReadError") || strings.Contains(got, "nix-output-monitor") {
		t.Fatalf("errors leaked through: %q", got)
	}
	// cursor moves in front of an error survive, the rest passes untouched
	if got != "\x1b[2K\x1b[1Fstatus frame\n\x1b[2Knext frame" {
		t.Fatalf("got %q", got)
	}
}

func TestRootSize(t *testing.T) {
	if got := rootSize(DiskPlan{Home: Target{Action: "none"}, RootGiB: 60}); got != "0" {
		t.Errorf("no split should take the whole block, got %s", got)
	}
	if got := rootSize(DiskPlan{Home: Target{Action: "split"}, RootGiB: 60}); got != "+60G" {
		t.Errorf("split should size the system, got %s", got)
	}
}

func TestOldSeedStillWorks(t *testing.T) {
	// 1-33285 came out of llin before the app store existed
	var a Answers
	if err := decodeSeed("1-33285", &a); err != nil {
		t.Fatal(err)
	}
	if a.Profiles.AppStore || a.Profiles.Binaries || !a.Disk.SwapAsked {
		t.Fatalf("old preset decoded wrong: %+v", a)
	}
}

func TestRenderExtras(t *testing.T) {
	a := &Answers{
		Kind: kindCustomize, Hostname: "x", Username: "x", PasswordHash: "h",
		Profiles: Profiles{Graphical: true, AppStore: true, Binaries: true},
		Hardware: Hardware{UEFI: true},
		Disk:     DiskPlan{Mode: "nuke"},
	}
	files, err := render(a, "27.05")
	if err != nil {
		t.Fatal(err)
	}
	m := files["machines/x/default.nix"]
	for _, want := range []string{"appStore.enable = true;", "security.binaries.enable = true;"} {
		if !strings.Contains(m, want) {
			t.Errorf("missing %q:\n%s", want, m)
		}
	}
}

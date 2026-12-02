package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	gib = int64(1) << 30
	mib = int64(1) << 20

	recommendedGiB = 50

	espGUID      = "c12a7328-f81f-11d2-ba4b-00a0c93ec93b"
	biosBootGUID = "21686148-6449-6e6f-744e-656564454649"

	btrfsOpts = "compress=zstd,noatime"
)

type BlockDev struct {
	Name      string     `json:"name"`
	Path      string     `json:"path"`
	Type      string     `json:"type"`
	Size      int64      `json:"size"`
	Start     int64      `json:"start"`
	PartN     int        `json:"partn"`
	FSType    string     `json:"fstype"`
	Label     string     `json:"label"`
	UUID      string     `json:"uuid"`
	PartType  string     `json:"parttype"`
	PartLabel string     `json:"partlabel"`
	PTType    string     `json:"pttype"`
	Model     string     `json:"model"`
	RO        bool       `json:"ro"`
	Mounts    []string   `json:"mountpoints"`
	LogSec    int64      `json:"log-sec"`
	Children  []BlockDev `json:"children"`
}

func lsblk(dev ...string) ([]BlockDev, error) {
	args := append([]string{"-J", "-b", "-o",
		"NAME,PATH,TYPE,SIZE,START,PARTN,FSTYPE,LABEL,UUID,PARTTYPE,PARTLABEL,PTTYPE,MODEL,RO,MOUNTPOINTS,LOG-SEC"},
		dev...)
	out, err := exec.Command("lsblk", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("lsblk: %w", err)
	}

	var res struct {
		Devices []BlockDev `json:"blockdevices"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return nil, fmt.Errorf("lsblk: %w", err)
	}
	return res.Devices, nil
}

// disks we're allowed to install to: no usb stick we booted from, no cdroms, no loops
func listDisks() ([]BlockDev, error) {
	devs, err := lsblk()
	if err != nil {
		return nil, err
	}

	var disks []BlockDev
	for _, d := range devs {
		if d.Type != "disk" || d.RO || d.Size == 0 || strings.HasPrefix(d.Name, "zram") || isInstallMedia(d) {
			continue
		}
		disks = append(disks, d)
	}
	return disks, nil
}

func isInstallMedia(d BlockDev) bool {
	check := func(b BlockDev) bool {
		if b.FSType == "iso9660" {
			return true
		}
		for _, m := range b.Mounts {
			if m == "/iso" || strings.HasPrefix(m, "/iso/") {
				return true
			}
		}
		return false
	}

	if check(d) {
		return true
	}
	for _, c := range d.Children {
		if check(c) {
			return true
		}
	}
	return false
}

func findDisk(path string) (BlockDev, error) {
	devs, err := lsblk(path)
	if err != nil {
		return BlockDev{}, err
	}
	if len(devs) == 0 {
		return BlockDev{}, fmt.Errorf("%s not found", path)
	}
	return devs[0], nil
}

func human(bytes int64) string {
	switch {
	case bytes >= gib*1024:
		return fmt.Sprintf("%.1f TiB", float64(bytes)/float64(gib*1024))
	case bytes >= gib:
		return fmt.Sprintf("%.1f GiB", float64(bytes)/float64(gib))
	default:
		return fmt.Sprintf("%d MiB", bytes/mib)
	}
}

// "SKHynix 512G · 476.9 GiB · /dev/nvme0n1"
func (d BlockDev) title() string {
	model := strings.ReplaceAll(d.Model, "_", " ")
	if model == "" {
		model = "Disk"
	}
	return fmt.Sprintf("%s · %s · %s", model, human(d.Size), d.Path)
}

// "contains: vfat 1.0 GiB, ntfs 400.0 GiB (Windows)"
func (d BlockDev) contents() string {
	if len(d.Children) == 0 {
		return "empty"
	}

	win := hasWindows(d)
	var parts []string
	for _, c := range d.Children {
		fs := c.FSType
		if fs == "" {
			fs = "unknown"
		}
		s := fs + " " + human(c.Size)
		if c.Label != "" {
			s += " \"" + c.Label + "\""
		}
		if fs == "ntfs" && win {
			s += " (Windows)"
		}
		parts = append(parts, s)
	}
	return "contains: " + strings.Join(parts, ", ")
}

func (p BlockDev) describe() string {
	fs := p.FSType
	if fs == "" {
		fs = "unformatted"
	}
	s := fmt.Sprintf("%s · %s · %s", p.Path, fs, human(p.Size))
	if p.Label != "" {
		s += " · \"" + p.Label + "\""
	}
	return s
}

func hasWindows(d BlockDev) bool {
	for _, c := range d.Children {
		if isWindowsESP(c) {
			return true
		}
	}
	return false
}

var windowsESPCache = map[string]bool{}

// peeks inside an esp for EFI/Microsoft
func isWindowsESP(p BlockDev) bool {
	if p.PartType != espGUID || p.FSType != "vfat" {
		return false
	}
	if v, ok := windowsESPCache[p.Path]; ok {
		return v
	}

	probe := filepath.Join(workDir, "probe")
	_ = os.MkdirAll(probe, 0o700)
	if exec.Command("mount", "-o", "ro", p.Path, probe).Run() != nil {
		return false
	}
	defer exec.Command("umount", probe).Run()

	entries, _ := os.ReadDir(filepath.Join(probe, "EFI"))
	win := false
	for _, e := range entries {
		if strings.EqualFold(e.Name(), "Microsoft") {
			win = true
		}
	}
	windowsESPCache[p.Path] = win
	return win
}

// largest unpartitioned gap on a gpt disk, 1 MiB aligned
func freeSpace(d BlockDev) int64 {
	if d.PTType != "gpt" || d.LogSec == 0 {
		return 0
	}

	parts := append([]BlockDev(nil), d.Children...)
	sort.Slice(parts, func(i, j int) bool { return parts[i].Start < parts[j].Start })

	sec := d.LogSec
	cursor := mib / sec
	// backup gpt lives in the last 33 sectors
	end := d.Size/sec - 34

	var best int64
	for _, p := range parts {
		if gap := p.Start - cursor; gap > best {
			best = gap
		}
		if e := p.Start + p.Size/sec; e > cursor {
			cursor = e
		}
	}
	if gap := end - cursor; gap > best {
		best = gap
	}

	return best * sec / mib * mib
}

func partitionsOf(disk string) (map[int]BlockDev, error) {
	// udev takes a moment to show new partitions
	for range 20 {
		d, err := findDisk(disk)
		if err == nil {
			parts := map[int]BlockDev{}
			for _, c := range d.Children {
				parts[c.PartN] = c
			}
			if len(parts) > 0 {
				return parts, nil
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	return nil, fmt.Errorf("no partitions showed up on %s", disk)
}

func refresh(disk string) {
	_ = run("partprobe", disk)
	_ = run("udevadm", "settle")
}

// creates a partition in the largest free gap, returns its path
func createPartition(disk string, size string, typeCode string, label string) (string, error) {
	before, _ := partitionsOf(disk)

	// 0 = next free number, start at the beginning of the largest free block
	spec := "0:0:" + size
	if err := run("sgdisk", "-n", spec, "-t", "0:"+typeCode, "-c", "0:"+label, disk); err != nil {
		return "", err
	}
	refresh(disk)

	after, err := partitionsOf(disk)
	if err != nil {
		return "", err
	}
	for n, p := range after {
		if _, ok := before[n]; !ok {
			return p.Path, nil
		}
	}
	return "", fmt.Errorf("couldn't find the new partition on %s", disk)
}

func unmountAll() {
	_ = exec.Command("swapoff", "-a").Run()
	_ = exec.Command("umount", "-R", mnt).Run()
}

// layout is what we end up mounting
type layout struct {
	root, boot, home string
	homeOwnFS        bool // separate /home partition
}

func prepareDisk(a *Answers) (layout, error) {
	unmountAll()

	var l layout
	var err error
	if a.Disk.Mode == "nuke" {
		l, err = nuke(a.Disk.Disk, a.Hardware.UEFI)
	} else {
		l, err = manual(a.Disk)
	}
	if err != nil {
		return l, err
	}

	if err := mountAll(l); err != nil {
		return l, err
	}

	if a.Disk.SwapGiB > 0 {
		say("Making a %d GiB swapfile...", a.Disk.SwapGiB)
		swap := filepath.Join(mnt, "swap/swapfile")
		if err := run("btrfs", "filesystem", "mkswapfile", "--size", fmt.Sprintf("%dg", a.Disk.SwapGiB), swap); err != nil {
			return l, err
		}
		// helps the install itself on low ram machines
		_ = run("swapon", swap)
	}

	return l, nil
}

func nuke(disk string, uefi bool) (layout, error) {
	say("Wiping %s...", disk)

	d, err := findDisk(disk)
	if err != nil {
		return layout{}, err
	}
	// old filesystem signatures confuse udev and mkfs later
	for _, c := range d.Children {
		_ = run("wipefs", "-af", c.Path)
	}
	if err := run("wipefs", "-af", disk); err != nil {
		return layout{}, err
	}
	if err := run("sgdisk", "--zap-all", disk); err != nil {
		return layout{}, err
	}

	say("Partitioning...")
	var args []string
	bootN, rootN := 1, 2
	if uefi {
		args = []string{
			"-n", "1:0:+1G", "-t", "1:ef00", "-c", "1:boot",
			"-n", "2:0:0", "-t", "2:8300", "-c", "2:ceirios",
		}
	} else {
		// grub needs its own tiny partition on gpt
		args = []string{
			"-n", "1:0:+1M", "-t", "1:ef02", "-c", "1:bios",
			"-n", "2:0:+1G", "-t", "2:8300", "-c", "2:boot",
			"-n", "3:0:0", "-t", "3:8300", "-c", "3:ceirios",
		}
		bootN, rootN = 2, 3
	}
	if err := run("sgdisk", append(args, disk)...); err != nil {
		return layout{}, err
	}
	refresh(disk)

	parts, err := partitionsOf(disk)
	if err != nil {
		return layout{}, err
	}
	boot, root := parts[bootN].Path, parts[rootN].Path
	if boot == "" || root == "" {
		return layout{}, fmt.Errorf("partitions didn't show up on %s", disk)
	}

	say("Formatting...")
	if err := run("mkfs.fat", "-F32", "-n", "BOOT", boot); err != nil {
		return layout{}, err
	}
	if err := formatRoot(root); err != nil {
		return layout{}, err
	}

	return layout{root: root, boot: boot}, nil
}

func manual(p DiskPlan) (layout, error) {
	var l layout
	var err error

	// boot
	switch p.Boot.Action {
	case "use":
		l.boot = p.Boot.Path
	case "create":
		say("Adding a boot partition on %s...", p.Boot.Disk)
		if l.boot, err = createPartition(p.Boot.Disk, "+1G", "ef00", "boot"); err != nil {
			return l, err
		}
		if err := run("mkfs.fat", "-F32", "-n", "BOOT", l.boot); err != nil {
			return l, err
		}
	}

	// root
	switch p.Root.Action {
	case "format":
		l.root = p.Root.Path
		say("Formatting %s...", l.root)
		_ = run("wipefs", "-af", l.root)
		err = formatRoot(l.root)
	case "keep":
		l.root = p.Root.Path
		say("Reusing %s, keeping your files...", l.root)
		err = reuseRoot(l.root)
	case "create":
		say("Adding a root partition on %s...", p.Root.Disk)
		if l.root, err = createPartition(p.Root.Disk, "0", "8300", "ceirios"); err == nil {
			err = formatRoot(l.root)
		}
	}
	if err != nil {
		return l, err
	}

	// home
	switch p.Home.Action {
	case "format":
		l.home, l.homeOwnFS = p.Home.Path, true
		say("Formatting %s for /home...", l.home)
		_ = run("wipefs", "-af", l.home)
		err = run("mkfs.btrfs", "-f", "-L", "home", l.home)
	case "keep":
		l.home, l.homeOwnFS = p.Home.Path, true
	}

	return l, err
}

var subvolumes = []string{"@", "@home", "@nix", "@swap"}

func formatRoot(dev string) error {
	if err := run("mkfs.btrfs", "-f", "-L", "ceirios", dev); err != nil {
		return err
	}
	return withTopLevel(dev, func(top string) error {
		for _, sv := range subvolumes {
			if err := run("btrfs", "subvolume", "create", filepath.Join(top, sv)); err != nil {
				return err
			}
		}
		return nil
	})
}

// fresh @, keeps @home and @nix (no need to download the whole store again)
func reuseRoot(dev string) error {
	return withTopLevel(dev, func(top string) error {
		root := filepath.Join(top, "@")
		if exists(root) {
			// systemd likes to create nested subvolumes in there
			if err := run("btrfs", "subvolume", "delete", "-R", root); err != nil {
				return err
			}
		}
		for _, sv := range subvolumes {
			if exists(filepath.Join(top, sv)) {
				continue
			}
			if err := run("btrfs", "subvolume", "create", filepath.Join(top, sv)); err != nil {
				return err
			}
		}
		return nil
	})
}

func withTopLevel(dev string, f func(top string) error) error {
	top := filepath.Join(workDir, "btrfs")
	if err := os.MkdirAll(top, 0o700); err != nil {
		return err
	}
	if err := run("mount", "-o", "subvolid=5", dev, top); err != nil {
		return err
	}
	defer run("umount", top)
	return f(top)
}

func btrfsSubvols(dev string) []string {
	var subs []string
	_ = withTopLevel(dev, func(top string) error {
		entries, err := os.ReadDir(top)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "@") {
				subs = append(subs, e.Name())
			}
		}
		return nil
	})
	return subs
}

func mountAll(l layout) error {
	say("Mounting...")

	mounts := [][]string{
		{"-o", "subvol=@," + btrfsOpts, l.root, mnt},
		{"-o", "subvol=@nix," + btrfsOpts, l.root, mnt + "/nix"},
		{"-o", "subvol=@swap,noatime", l.root, mnt + "/swap"},
		{"-o", "umask=0077", l.boot, mnt + "/boot"},
	}
	if l.homeOwnFS {
		mounts = append(mounts, []string{l.home, mnt + "/home"})
	} else {
		mounts = append(mounts, []string{"-o", "subvol=@home," + btrfsOpts, l.root, mnt + "/home"})
	}

	for i, m := range mounts {
		target := m[len(m)-1]
		if err := os.MkdirAll(target, 0o755); err != nil {
			return err
		}
		if err := run("mount", m...); err != nil {
			return err
		}
		// mountpoints under / only exist once / is mounted
		if i == 0 {
			for _, dir := range []string{"nix", "swap", "boot", "home"} {
				if err := os.MkdirAll(filepath.Join(mnt, dir), 0o755); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

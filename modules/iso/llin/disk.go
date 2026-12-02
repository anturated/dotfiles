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

// disks we're allowed to install to: no usb stick we booted from, no cdroms, no loops, no floppies
func listDisks() ([]BlockDev, error) {
	devs, err := lsblk()
	if err != nil {
		return nil, err
	}

	var disks []BlockDev
	for _, d := range devs {
		if d.Type != "disk" || d.RO || d.Size < 4*gib || strings.HasPrefix(d.Name, "zram") || isInstallMedia(d) {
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
	if free := freeSpace(d); free >= gib {
		parts = append(parts, human(free)+" free")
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

// free space once the partitions picked for erasing are gone
func freeSpaceWithout(d BlockDev, erased map[string]bool) int64 {
	kept := d
	kept.Children = nil
	for _, c := range d.Children {
		if !erased[c.Path] {
			kept.Children = append(kept.Children, c)
		}
	}
	return freeSpace(kept)
}

// largest unpartitioned gap on a gpt disk, 1 MiB aligned.
// brand new disks have no partition table at all, sgdisk makes a gpt one on the first partition.
// note: mbr disks get nothing, sgdisk would convert them and windows on mbr doesn't like that
func freeSpace(d BlockDev) int64 {
	if d.LogSec == 0 {
		return 0
	}
	if d.PTType == "" && len(d.Children) == 0 {
		return (d.Size - 2*mib) / mib * mib
	}
	if d.PTType != "gpt" {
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
	// not partitionsOf, that waits for partitions and an empty disk has none
	before := map[int]bool{}
	if d, err := findDisk(disk); err == nil {
		for _, c := range d.Children {
			before[c.PartN] = true
		}
	}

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

	if err := spin("Mounting", func() error { return mountAll(l) }); err != nil {
		return l, err
	}

	if a.Disk.SwapGiB > 0 {
		swap := filepath.Join(mnt, "swap/swapfile")
		err := spin(fmt.Sprintf("Making a %d GiB swapfile", a.Disk.SwapGiB), func() error {
			if err := run("btrfs", "filesystem", "mkswapfile", "--size", fmt.Sprintf("%dg", a.Disk.SwapGiB), swap); err != nil {
				return err
			}
			// helps the install itself on low ram machines
			_ = run("swapon", swap)
			return nil
		})
		if err != nil {
			return l, err
		}
	}

	return l, nil
}

func nuke(disk string, uefi bool) (layout, error) {
	err := spin("Wiping "+disk, func() error {
		d, err := findDisk(disk)
		if err != nil {
			return err
		}
		// old filesystem signatures confuse udev and mkfs later
		for _, c := range d.Children {
			_ = run("wipefs", "-af", c.Path)
		}
		if err := run("wipefs", "-af", disk); err != nil {
			return err
		}
		return run("sgdisk", "--zap-all", disk)
	})
	if err != nil {
		return layout{}, err
	}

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
	var boot, root string
	err = spin("Partitioning", func() error {
		if err := run("sgdisk", append(args, disk)...); err != nil {
			return err
		}
		refresh(disk)

		parts, err := partitionsOf(disk)
		if err != nil {
			return err
		}
		boot, root = parts[bootN].Path, parts[rootN].Path
		if boot == "" || root == "" {
			return fmt.Errorf("partitions didn't show up on %s", disk)
		}
		return nil
	})
	if err != nil {
		return layout{}, err
	}

	err = spin("Formatting", func() error {
		if err := run("mkfs.fat", "-F32", "-n", "BOOT", boot); err != nil {
			return err
		}
		return formatRoot(root)
	})
	return layout{root: root, boot: boot}, err
}

func manual(p DiskPlan) (layout, error) {
	var l layout

	if len(p.Erase) > 0 {
		if err := spin("Erasing "+strings.Join(p.Erase, ", "), func() error { return erasePartitions(p.Erase) }); err != nil {
			return l, err
		}
	}

	// boot goes first, the system takes whatever's left of that free space
	var err error
	switch p.Boot.Action {
	case "use":
		l.boot = p.Boot.Path
	case "create":
		err = spin("Adding a boot partition on "+p.Boot.Disk, func() error {
			var err error
			if l.boot, err = createPartition(p.Boot.Disk, "+1G", "ef00", "boot"); err != nil {
				return err
			}
			return run("mkfs.fat", "-F32", "-n", "BOOT", l.boot)
		})
	}
	if err != nil {
		return l, err
	}

	switch p.Root.Action {
	case "keep":
		l.root = p.Root.Path
		err = spin("Reusing "+l.root+", keeping your files", func() error { return reuseRoot(l.root) })
	case "create":
		err = spin("Adding the system partition on "+p.Root.Disk, func() error {
			var err error
			if l.root, err = createPartition(p.Root.Disk, rootSize(p), "8300", "ceirios"); err != nil {
				return err
			}
			return formatRoot(l.root)
		})
	}
	if err != nil {
		return l, err
	}

	switch p.Home.Action {
	case "keep":
		l.home, l.homeOwnFS = p.Home.Path, true
	case "format":
		l.home, l.homeOwnFS = p.Home.Path, true
		err = spin("Formatting "+l.home+" for /home", func() error {
			_ = run("wipefs", "-af", l.home)
			return run("mkfs.btrfs", "-f", "-L", "home", l.home)
		})
	case "create", "split":
		l.homeOwnFS = true
		err = spin("Adding a /home partition on "+p.Home.Disk, func() error {
			var err error
			if l.home, err = createPartition(p.Home.Disk, "0", "8302", "home"); err != nil {
				return err
			}
			return run("mkfs.btrfs", "-f", "-L", "home", l.home)
		})
	}
	return l, err
}

// deletes partitions, their space turns into free space for createPartition
func erasePartitions(paths []string) error {
	disks, err := listDisks()
	if err != nil {
		return err
	}

	byDisk := map[string][]string{}
	for _, path := range paths {
		found := false
		for _, d := range disks {
			for _, c := range d.Children {
				if c.Path == path {
					byDisk[d.Path] = append(byDisk[d.Path], "-d", fmt.Sprint(c.PartN))
					found = true
				}
			}
		}
		if !found {
			return fmt.Errorf("%s isn't there anymore", path)
		}
		_ = run("wipefs", "-af", path)
	}

	for disk, args := range byDisk {
		if err := run("sgdisk", append(args, disk)...); err != nil {
			return err
		}
		refresh(disk)
	}
	return nil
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

// fresh @ and @swap, keeps @home and @nix (no need to download the whole store again)
func reuseRoot(dev string) error {
	return withTopLevel(dev, func(top string) error {
		// @swap only ever holds the swapfile, an old one would block the new one (or linger with no swap)
		// note: systemd likes to create nested subvolumes in @, hence -R
		for _, sv := range []string{"@", "@swap"} {
			if path := filepath.Join(top, sv); exists(path) {
				if err := run("btrfs", "subvolume", "delete", "-R", path); err != nil {
					return err
				}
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

// the whole free block, unless /home asked for a split
func rootSize(p DiskPlan) string {
	if p.Home.Action == "split" && p.RootGiB > 0 {
		return fmt.Sprintf("+%dG", p.RootGiB)
	}
	return "0"
}

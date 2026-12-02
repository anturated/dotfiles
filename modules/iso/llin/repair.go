package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/huh"
)

type fstabEntry struct {
	device, mountpoint, fstype, options string
}

// mount the old system, put the bootloader back from inside it
func repair() error {
	section("Repair boot")
	unmountAll()

	disks, err := listDisks()
	if err != nil {
		return err
	}

	parts := map[string]BlockDev{}
	var opts []huh.Option[string]
	for _, d := range disks {
		for _, c := range d.Children {
			switch c.FSType {
			case "btrfs", "ext4", "xfs":
				parts[c.Path] = c
				opt := huh.NewOption(c.describe(), c.Path)
				// llin labels its own root partition
				if c.Label == "ceirios" {
					opts = append([]huh.Option[string]{opt}, opts...)
				} else {
					opts = append(opts, opt)
				}
			}
		}
	}
	if len(opts) == 0 {
		return errors.New("couldn't find any linux partitions")
	}

	picked, err := choose("Which partition has Ceirios on it?", "Usually labeled \"ceirios\".", opts...)
	if err != nil {
		return err
	}
	root := parts[picked]

	if err := mountOldRoot(root); err != nil {
		return err
	}

	entries, err := parseFstab(filepath.Join(mnt, "etc/fstab"))
	if err != nil {
		return err
	}

	for _, e := range entries {
		if e.mountpoint != "/nix" && e.mountpoint != "/boot" {
			continue
		}
		if e.mountpoint == "/boot" && !exists(e.device) {
			if err := recreateBoot(e, root, disks); err != nil {
				return err
			}
		}
		target := filepath.Join(mnt, e.mountpoint)
		if err := os.MkdirAll(target, 0o755); err != nil {
			return err
		}
		if err := run("mount", "-t", e.fstype, "-o", e.options, e.device, target); err != nil {
			return err
		}
	}

	if err := spin("Putting the bootloader back", func() error {
		return run("nixos-enter", "--root", mnt, "-c",
			"NIXOS_INSTALL_BOOTLOADER=1 /nix/var/nix/profiles/system/bin/switch-to-configuration boot")
	}); err != nil {
		return err
	}

	unmountAll()
	section("Done")
	say("Boot menu should be back. Take the USB stick out and reboot.")
	say("If it still boots into Windows, use your boot menu key (F12, F8, Esc...).")
	return nil
}

func mountOldRoot(root BlockDev) error {
	if err := os.MkdirAll(mnt, 0o755); err != nil {
		return err
	}

	// llin installs use a @ subvolume, older ones don't
	if root.FSType == "btrfs" {
		if run("mount", "-o", "subvol=@", root.Path, mnt) == nil {
			if exists(filepath.Join(mnt, "etc/NIXOS")) {
				return nil
			}
			_ = run("umount", mnt)
		}
	}

	if err := run("mount", root.Path, mnt); err != nil {
		return err
	}
	if !exists(filepath.Join(mnt, "etc/NIXOS")) {
		_ = run("umount", mnt)
		return fmt.Errorf("%s doesn't look like a Ceirios install", root.Path)
	}
	return nil
}

func parseFstab(path string) ([]fstabEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var entries []fstabEntry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		entries = append(entries, fstabEntry{fields[0], fields[1], fields[2], fields[3]})
	}
	return entries, sc.Err()
}

// the boot partition is gone. make a new one with the old id so the system's config still matches.
func recreateBoot(e fstabEntry, root BlockDev, disks []BlockDev) error {
	volID, ok := strings.CutPrefix(e.device, "/dev/disk/by-uuid/")
	if !ok || e.fstype != "vfat" {
		return fmt.Errorf("boot partition %s is missing and I don't know how to recreate it", e.device)
	}
	warn("Your boot partition is gone. We'll make a new one with the same ID.")

	rootDisk := ""
	var opts []huh.Option[Target]
	for _, d := range disks {
		for _, c := range d.Children {
			if c.Path == root.Path {
				rootDisk = d.Path
			}
			if c.FSType == "vfat" && !isWindowsESP(c) {
				opts = append(opts, huh.NewOption("ERASE and use "+c.describe(), Target{Action: "format", Path: c.Path}))
			}
		}
	}
	if d, err := findDisk(rootDisk); err == nil && freeSpace(d) >= gib {
		opts = append([]huh.Option[Target]{huh.NewOption(
			fmt.Sprintf("New 1 GiB partition in the free space on %s", d.title()),
			Target{Action: "create", Disk: d.Path})}, opts...)
	}
	if len(opts) == 0 {
		return errors.New("no room for a new boot partition. Free up 1 GiB next to your Ceirios partition")
	}

	t, err := choose("Where should the new boot partition go?", "", opts...)
	if err != nil {
		return err
	}

	dev := t.Path
	if t.Action == "create" {
		if dev, err = createPartition(t.Disk, "+1G", "ef00", "boot"); err != nil {
			return err
		}
	}

	if err := run("mkfs.fat", "-F32", "-n", "BOOT", "-i", strings.ReplaceAll(volID, "-", ""), dev); err != nil {
		return err
	}
	_ = run("udevadm", "settle")
	return nil
}

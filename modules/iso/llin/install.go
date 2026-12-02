package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func apply(a *Answers, prog progress) error {
	if a.isNew() {
		box("PRESET NUMBER: "+encodeSeed(a),
			"Write it down. If the install fails, pick",
			"\"Enter preset number\" next time to skip the questions.")
	}

	section("Installing")

	if !prog["disk"] {
		if _, err := prepareDisk(a); err != nil {
			return err
		}
		prog.mark("disk")
	}

	if !prog["flake"] {
		if err := setupFlake(a); err != nil {
			return err
		}
		prog.mark("flake")
	}

	if !prog["keys"] {
		if err := setupKeys(a); err != nil {
			return err
		}
		prog.mark("keys")
	}

	if !prog["install"] {
		if err := install(a); err != nil {
			return err
		}
		prog.mark("install")
	}

	return finish(a)
}

func install(a *Answers) error {
	dir := flakeDir(a)
	link := filepath.Join(workDir, "system")
	attr := fmt.Sprintf("%s#nixosConfigurations.%q.config.system.build.toplevel", dir, a.Hostname)

	say("Building the system. This downloads a lot, grab a snack.")
	if err := buildWithNom(attr, link); err != nil {
		return err
	}

	system, err := filepath.EvalSymlinks(link)
	if err != nil {
		return err
	}

	say("Installing the bootloader and such...")
	// root inherits the main user's password, users are immutable
	return runShow("nixos-install", "--system", system, "--no-root-password", "--no-channel-copy")
}

// same build nixos-install does, but with nom so it doesn't look frozen
func buildWithNom(attr, link string) error {
	logf("$ nix build --store %s %s", mnt, attr)

	build := exec.Command("nix", "build",
		"--store", mnt,
		"--out-link", link,
		"--log-format", "internal-json", "-v",
		attr)

	nom := exec.Command("nom", "--json")
	nom.Stdout, nom.Stderr = os.Stdout, os.Stderr

	pipe, err := nom.StdinPipe()
	if err != nil {
		return err
	}
	build.Stderr = io.MultiWriter(pipe, logWriter())
	build.Stdout = logWriter()

	if err := nom.Start(); err != nil {
		return err
	}
	buildErr := build.Run()
	pipe.Close()
	_ = nom.Wait()

	if buildErr != nil {
		return fmt.Errorf("the build failed: %w (details in %s)", buildErr, logPath)
	}
	return nil
}

func finish(a *Answers) error {
	// nixos creates users with uid 1000 and the users group
	home := filepath.Join(mnt, "home", a.Owner)
	for _, p := range []string{home, filepath.Join(home, "dev")} {
		if err := os.Chown(p, 1000, 100); err != nil {
			return err
		}
	}
	if err := run("chown", "-R", "1000:100", flakeDir(a)); err != nil {
		return err
	}

	saveLogToTarget()
	_ = os.Remove(answersFile())
	_ = os.Remove(progressFile())

	if a.Kind == kindServer || a.Kind == kindExisting {
		var keys []string
		for _, k := range []string{"ed25519", "rsa"} {
			if b, err := os.ReadFile(filepath.Join(mnt, "etc/ssh/ssh_host_"+k+"_key.pub")); err == nil {
				keys = append(keys, strings.TrimSpace(string(b)))
			}
		}
		box("SSH HOST KEYS", keys...)
	}

	section("Done")
	say("Your config lives in /home/%s/dev/dotfiles.", a.Owner)
	say("Take the USB stick out and reboot.")
	if a.Disk.Mode == "manual" {
		say("Dual booting? Your boot menu key (F12, F8, Esc...) switches between systems.")
	}

	reboot, err := confirm("Reboot now?", "", true)
	if err != nil || !reboot {
		return nil
	}
	unmountAll()
	return run("systemctl", "reboot")
}

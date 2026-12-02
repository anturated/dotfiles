package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func apply(a *Answers, prog progress) error {
	section("Installing")
	if a.isNew() {
		warn("Preset number: %s", encodeSeed(a))
		say("Write it down. If the install fails, pick \"Enter preset number\" next time.")
	}

	// resumed runs skip setupFlake, which is where this usually happens
	if prog["flake"] {
		if err := resolveOwner(a); err != nil {
			return err
		}
	}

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

	// note: the target only exists inside /mnt, don't resolve it
	system, err := os.Readlink(link)
	if err != nil {
		return err
	}

	// root inherits the main user's password, users are immutable
	return spin("Installing the bootloader", func() error {
		return run("nixos-install", "--system", system, "--no-root-password", "--no-channel-copy")
	})
}

// same build nixos-install does, but with nom so it doesn't look frozen
func buildWithNom(attr, link string) error {
	logf("$ nix build --store %s %s", mnt, attr)

	// note: no --eval-store auto. nom would stop complaining about missing .drv files,
	// but paths made during eval then need signatures to get copied into /mnt and the build dies
	build := exec.Command("nix", "build",
		"--store", mnt,
		"--out-link", link,
		"--log-format", "internal-json", "-v",
		attr)

	// nom looks for the .drv files on the live system, they're in /mnt. it copes, but yells about
	// every single one on the same stream it draws on.
	quiet := &dropLines{out: os.Stderr, match: "DerivationReadError"}
	nom := exec.Command("nom", "--json")
	nom.Stdout, nom.Stderr = os.Stdout, quiet
	defer quiet.Flush()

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
		section("SSH host keys")
		for _, k := range keys {
			say("%s", k)
		}
	}

	section("Done")
	say("Your config lives in /home/%s/dev/dotfiles.", a.Owner)
	say("Take the USB stick out and reboot.")
	if a.Disk.Mode == "manual" {
		say("Dual booting? Your boot menu key (F12, F8, Esc...) switches between systems.")
	}

	if !interactive {
		return nil
	}
	reboot, err := confirm("Reboot now?", "", true)
	if err != nil || !reboot {
		return nil
	}
	unmountAll()
	return run("systemctl", "reboot")
}

// passes output through as it comes, minus the nom error lines containing match.
// whatever comes before the error on its line (cursor moves, clears) still goes out.
type dropLines struct {
	out   io.Writer
	match string
	held  []byte // a started line that might turn out to be one to drop
}

var nomError = []byte("nix-output-monitor error")

func (d *dropLines) Write(p []byte) (int, error) {
	buf := append(d.held, p...)
	d.held = nil

	for {
		i := bytes.IndexByte(buf, '\n')
		if i < 0 {
			break
		}
		line := buf[:i+1]
		if bytes.Contains(line, []byte(d.match)) {
			if start := bytes.Index(line, nomError); start >= 0 {
				// the red color code sits right before the text
				line = bytes.TrimSuffix(line[:start], []byte(nomRed))
			} else {
				line = nil
			}
		}
		if _, err := d.out.Write(line); err != nil {
			return len(p), err
		}
		buf = buf[i+1:]
	}

	// nom's status lines don't end in a newline, those go out right away.
	// only an error that started (or might have, cut between writes) waits for its newline.
	hold := len(buf)
	if i := bytes.Index(buf, nomError); i >= 0 {
		hold = i
		if bytes.HasSuffix(buf[:i], []byte(nomRed)) {
			hold = i - len(nomRed)
		}
	} else {
		marker := []byte(nomRed + string(nomError))
		for k := max(0, len(buf)-len(marker)); k < len(buf); k++ {
			if bytes.HasPrefix(marker, buf[k:]) {
				hold = k
				break
			}
		}
	}

	d.held = append([]byte(nil), buf[hold:]...)
	_, err := d.out.Write(buf[:hold])
	return len(p), err
}

// how nom colors its errors
const nomRed = "\x1b[31;1m"

func (d *dropLines) Flush() {
	if len(d.held) > 0 && !bytes.Contains(d.held, []byte(d.match)) && !bytes.Contains(d.held, nomError) {
		_, _ = d.out.Write(d.held)
	}
	d.held = nil
}

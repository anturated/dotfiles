package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var repoDir = filepath.Join(workDir, "ceirios")

func fetchFlake() error {
	say("Grabbing the config...")
	if exists(filepath.Join(repoDir, ".git")) {
		if err := run("git", "-C", repoDir, "fetch", "origin"); err != nil {
			return err
		}
		return run("git", "-C", repoDir, "reset", "--hard", "origin/master")
	}
	return run("git", "clone", flakeRepo, repoDir)
}

// machines that have been installed before, so they have hardware.nix
func existingHosts() []string {
	entries, _ := os.ReadDir(filepath.Join(repoDir, "machines"))
	var hosts []string
	for _, e := range entries {
		if e.IsDir() && exists(filepath.Join(repoDir, "machines", e.Name(), "hardware.nix")) {
			hosts = append(hosts, e.Name())
		}
	}
	return hosts
}

func repoUsers() []string {
	entries, _ := os.ReadDir(filepath.Join(repoDir, "users"))
	var users []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".nix"); ok && name != "default" {
			users = append(users, name)
		}
	}
	return users
}

func serverUsers() ([]string, error) {
	hosts := existingHosts()
	if len(hosts) == 0 {
		return nil, fmt.Errorf("no machine in the config to read users from")
	}

	say("Reading users from the config...")
	out, err := output("nix", "eval", "--json",
		fmt.Sprintf("%s#nixosConfigurations.%s.config.ceirios.allUsers", repoDir, hosts[0]),
		"--apply", "u: builtins.filter (n: u.${n}.ssh.authorizedKeys != [ ]) (builtins.attrNames u)")
	if err != nil {
		return nil, err
	}

	var users []string
	if err := json.Unmarshal([]byte(out), &users); err != nil {
		return nil, err
	}
	sort.Strings(users)
	return users, nil
}

// evals go into the new system's store, the build needs those sources anyway
func evalRaw(args ...string) (string, error) {
	return output("nix", append([]string{"eval", "--raw", "--store", mnt}, args...)...)
}

func flakeDir(a *Answers) string {
	return filepath.Join(mnt, "home", a.Owner, "dev/dotfiles")
}

func setupFlake(a *Answers) error {
	say("Setting up the config...")

	if a.Kind == kindExisting {
		owner, err := evalRaw(fmt.Sprintf("%s#nixosConfigurations.%s.config.ceirios.system.mainUser", repoDir, a.Hostname))
		if err != nil {
			return err
		}
		a.Owner = owner
	} else {
		a.Owner = a.owner()
	}
	if err := saveAnswers(a); err != nil {
		return err
	}

	dir := flakeDir(a)
	if err := prepareHome(a.Owner); err != nil {
		return err
	}
	// leftovers from a failed attempt
	_ = os.RemoveAll(dir)

	if a.Kind == kindExisting {
		return setupExisting(a, dir)
	}
	return setupNew(a, dir)
}

func setupExisting(a *Answers, dir string) error {
	if err := run("git", "clone", repoDir, dir); err != nil {
		return err
	}
	if err := run("git", "-C", dir, "remote", "set-url", "origin", flakeRepo); err != nil {
		return err
	}

	hw := filepath.Join(dir, "machines", a.Hostname, "hardware.nix")
	if hardwareMatches(hw) {
		say("hardware.nix still matches the disks, keeping it.")
		return nil
	}

	say("Generating hardware config...")
	if err := writeHardware(hw); err != nil {
		return err
	}
	// flakes only see tracked files
	return run("git", "-C", dir, "add", hw)
}

func setupNew(a *Answers, dir string) error {
	release, err := evalRaw("--inputs-from", repoDir, "nixpkgs#lib.trivial.release")
	if err != nil {
		return err
	}

	files, err := render(a, release)
	if err != nil {
		return err
	}
	for path, content := range files {
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			return err
		}
	}

	say("Generating hardware config...")
	return writeHardware(filepath.Join(dir, "machines", a.Hostname, "hardware.nix"))
}

func writeHardware(path string) error {
	out, err := output("nixos-generate-config", "--root", mnt, "--show-hardware-config")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(out+"\n"), 0o644)
}

var uuidRe = regexp.MustCompile(`/dev/disk/by-uuid/([0-9A-Za-z-]+)`)

// keep hardware.nix if every disk it mentions still exists
func hardwareMatches(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	matches := uuidRe.FindAllStringSubmatch(string(b), -1)
	if len(matches) == 0 {
		return false
	}
	for _, m := range matches {
		if !exists("/dev/disk/by-uuid/" + m[1]) {
			return false
		}
	}
	return true
}

// home dirs get created by us before the user exists, ownership gets fixed in finish()
func prepareHome(owner string) error {
	home := filepath.Join(mnt, "home", owner)
	if err := os.MkdirAll(filepath.Join(home, "dev"), 0o755); err != nil {
		return err
	}
	return os.Chmod(home, 0o700)
}

func setupKeys(a *Answers) error {
	sshDir := filepath.Join(mnt, "etc/ssh")
	if err := os.MkdirAll(sshDir, 0o755); err != nil {
		return err
	}

	if a.KeysDir != "" {
		say("Restoring keys from %s...", a.KeysDir)
		if err := restoreKeys(a.KeysDir, sshDir); err != nil {
			return err
		}
	}

	say("Making ssh host keys...")
	for _, k := range []struct{ typ, bits string }{{"ed25519", ""}, {"rsa", "4096"}} {
		path := filepath.Join(sshDir, "ssh_host_"+k.typ+"_key")
		if exists(path) {
			continue
		}
		args := []string{"-q", "-t", k.typ, "-f", path, "-N", ""}
		if k.bits != "" {
			args = append(args, "-b", k.bits)
		}
		if err := run("ssh-keygen", args...); err != nil {
			return err
		}
	}
	return nil
}

func restoreKeys(src, sshDir string) error {
	found := false

	hostKeys, _ := filepath.Glob(filepath.Join(src, "ssh_host_*"))
	for _, k := range hostKeys {
		mode := os.FileMode(0o600)
		if strings.HasSuffix(k, ".pub") {
			mode = 0o644
		}
		if err := copyFile(k, filepath.Join(sshDir, filepath.Base(k)), mode); err != nil {
			return err
		}
		found = true
	}

	// sops-nix age key, see modules/nixos/secrets.nix
	if age := filepath.Join(src, "key.txt"); exists(age) {
		dst := filepath.Join(mnt, "var/lib/sops-nix/key.txt")
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		if err := copyFile(age, dst, 0o600); err != nil {
			return err
		}
		found = true
	}

	if !found {
		warn("no ssh_host_* or key.txt in %s, making fresh keys instead", src)
	}
	return nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, mode)
}

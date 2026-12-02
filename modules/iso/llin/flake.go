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
	return spin("Grabbing the config", func() error {
		if !exists(filepath.Join(repoDir, ".git")) {
			return run("git", "clone", "--branch", repoBranch, repoURL, repoDir)
		}

		steps := [][]string{
			{"remote", "set-url", "origin", repoURL},
			{"fetch", "origin", repoBranch},
			{"checkout", "-B", repoBranch, "FETCH_HEAD"},
		}
		for _, s := range steps {
			if err := run("git", append([]string{"-C", repoDir}, s...)...); err != nil {
				return err
			}
		}
		return nil
	})
}

// what generated flakes put in inputs.ceirios.url
func flakeInput() string {
	url := "git+" + repoURL
	if strings.HasPrefix(repoURL, "/") {
		url = "git+file://" + repoURL
	}
	if repoBranch != "master" {
		url += "?ref=" + repoBranch
	}
	return url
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

	var out string
	err := spin("Reading users from the config", func() error {
		var err error
		out, err = output("nix", "eval", "--json",
			fmt.Sprintf("%s#nixosConfigurations.%s.config.ceirios.allUsers", repoDir, hosts[0]),
			"--apply", "u: builtins.filter (n: u.${n}.ssh.authorizedKeys != [ ]) (builtins.attrNames u)")
		return err
	})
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

// existing machines know their main user, new ones are whoever we asked for
func resolveOwner(a *Answers) error {
	if a.Owner != "" {
		return nil
	}
	if a.Kind != kindExisting {
		a.Owner = a.owner()
		return nil
	}

	owner, err := evalRaw(fmt.Sprintf("%s#nixosConfigurations.%s.config.ceirios.system.mainUser", repoDir, a.Hostname))
	if err != nil {
		return err
	}
	a.Owner = owner
	return saveAnswers(a)
}

func setupFlake(a *Answers) error {
	var dir string
	err := spin("Setting up the config", func() error {
		if err := resolveOwner(a); err != nil {
			return err
		}
		dir = flakeDir(a)
		if err := prepareHome(a.Owner); err != nil {
			return err
		}
		// leftovers from a failed attempt
		_ = os.RemoveAll(dir)

		if a.Kind == kindExisting {
			return cloneExisting(dir)
		}
		return writeNew(a, dir)
	})
	if err != nil {
		return err
	}

	hw := filepath.Join(dir, "machines", a.Hostname, "hardware.nix")
	if a.Kind == kindExisting && hardwareMatches(hw) {
		say("hardware.nix still matches the disks, keeping it.")
		return nil
	}

	return spin("Generating hardware config", func() error {
		if err := writeHardware(hw); err != nil {
			return err
		}
		if a.Kind != kindExisting {
			return nil
		}
		// flakes only see tracked files
		return run("git", "-C", dir, "add", hw)
	})
}

func cloneExisting(dir string) error {
	if err := run("git", "clone", repoDir, dir); err != nil {
		return err
	}
	return run("git", "-C", dir, "remote", "set-url", "origin", repoURL)
}

func writeNew(a *Answers, dir string) error {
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

	// lock now, otherwise nix announces every input on the screen in the middle of the build
	return run("nix", "flake", "lock", "--store", mnt, dir)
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
		found := false
		err := spin("Restoring keys from "+a.KeysDir, func() error {
			var err error
			found, err = restoreKeys(a.KeysDir, sshDir)
			return err
		})
		if err != nil {
			return err
		}
		if !found {
			warn("No ssh_host_* or key.txt in %s, making fresh keys instead", a.KeysDir)
		}
	}

	return spin("Making ssh host keys", func() error {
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
	})
}

func restoreKeys(src, sshDir string) (found bool, err error) {
	hostKeys, _ := filepath.Glob(filepath.Join(src, "ssh_host_*"))
	for _, k := range hostKeys {
		mode := os.FileMode(0o600)
		if strings.HasSuffix(k, ".pub") {
			mode = 0o644
		}
		if err := copyFile(k, filepath.Join(sshDir, filepath.Base(k)), mode); err != nil {
			return found, err
		}
		found = true
	}

	// sops-nix age key, see modules/nixos/secrets.nix
	if age := filepath.Join(src, "key.txt"); exists(age) {
		dst := filepath.Join(mnt, "var/lib/sops-nix/key.txt")
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return found, err
		}
		if err := copyFile(age, dst, 0o600); err != nil {
			return found, err
		}
		found = true
	}
	return found, nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, mode)
}

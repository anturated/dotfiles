// llin, the ceirios installer.
// flow: network → questions → review → apply. nothing touches the disk before the review.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/charmbracelet/huh"
)

const (
	workDir = "/tmp/llin"
	mnt     = "/mnt"
)

var (
	verbose     bool
	interactive = true

	// where the config comes from, generated flakes point here too
	repoURL    = "https://git.anturated.dev/anturated/dotfiles"
	repoBranch = "master"
)

func main() {
	answersPath := flag.String("answers", "", "install non-interactively from an answers.json")
	networkOnly := flag.Bool("network", false, "set up the network and quit")
	flag.BoolVar(&verbose, "v", false, "show command output")
	flag.StringVar(&repoURL, "repo", repoURL, "config repo, url or local path")
	flag.StringVar(&repoBranch, "branch", repoBranch, "config branch")
	flag.Parse()
	interactive = *answersPath == ""

	if os.Geteuid() != 0 {
		becomeRoot()
	}

	if err := os.MkdirAll(workDir, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	initLog(filepath.Join(workDir, "llin.log"))

	banner()

	err := llin(*answersPath, *networkOnly)
	switch {
	case err == nil:
		end()
	case errors.Is(err, huh.ErrUserAborted):
		cancelled()
	default:
		fail(err)
	}
}

func llin(answersPath string, networkOnly bool) error {
	section("Network")
	if err := ensureNetwork(interactive); err != nil {
		return err
	}
	if networkOnly {
		return nil
	}

	section("Setup")
	if err := fetchFlake(); err != nil {
		return err
	}

	if answersPath != "" {
		a, err := loadAnswers(answersPath)
		if err != nil {
			return err
		}
		return apply(a, loadProgress())
	}

	a, prog, err := maybeResume()
	if err != nil {
		return err
	}

	if a == nil {
		a, err = ask()
		if err != nil {
			return err
		}
		if a.Kind == kindRepair {
			return repair()
		}
	}

	return apply(a, prog)
}

// llin needs root for pretty much everything, the iso user has passwordless sudo
func becomeRoot() {
	sudo, err := exec.LookPath("sudo")
	if err != nil {
		fmt.Fprintln(os.Stderr, "llin needs to run as root")
		os.Exit(1)
	}

	self, err := os.Executable()
	if err != nil {
		self = os.Args[0]
	}

	args := append([]string{"sudo", self}, os.Args[1:]...)
	if err := syscall.Exec(sudo, args, os.Environ()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

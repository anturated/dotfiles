package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var (
	logFile *os.File
	logPath string
)

func initLog(path string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	logFile, logPath = f, path
	logf("==== llin started %s ====", time.Now().Format(time.RFC3339))
}

func logf(format string, a ...any) {
	if logFile != nil {
		fmt.Fprintf(logFile, format+"\n", a...)
	}
}

func logWriter() io.Writer {
	if logFile == nil {
		return io.Discard
	}
	return logFile
}

// cmd is a command whose output goes to the log, and to the terminal with -v or show
type cmd struct {
	name   string
	args   []string
	stdin  string
	show   bool // always print output
	secret bool // don't log the arguments (passwords and such)
}

func (c cmd) cmdline() string {
	if c.secret {
		return c.name + " <redacted>"
	}
	return strings.Join(append([]string{c.name}, c.args...), " ")
}

func (c cmd) exec(stdout io.Writer) error {
	logf("$ %s", c.cmdline())

	var tail bytes.Buffer
	out := []io.Writer{logWriter(), &tail}
	if verbose || c.show {
		out = append(out, os.Stdout)
	}

	e := exec.Command(c.name, c.args...)
	if c.stdin != "" {
		e.Stdin = strings.NewReader(c.stdin)
	}
	e.Stderr = io.MultiWriter(out...)
	if stdout != nil {
		e.Stdout = io.MultiWriter(stdout, logWriter())
	} else {
		e.Stdout = io.MultiWriter(out...)
	}

	if err := e.Run(); err != nil {
		return fmt.Errorf("%s failed: %w\n%s", c.cmdline(), err, lastLines(tail.String(), 15))
	}
	return nil
}

func run(name string, args ...string) error {
	return cmd{name: name, args: args}.exec(nil)
}

func runShow(name string, args ...string) error {
	return cmd{name: name, args: args, show: true}.exec(nil)
}

// output returns trimmed stdout
func output(name string, args ...string) (string, error) {
	var buf bytes.Buffer
	err := cmd{name: name, args: args}.exec(&buf)
	return strings.TrimSpace(buf.String()), err
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func saveLogToTarget() string {
	if logPath == "" || !isMounted(mnt) {
		return ""
	}

	dst := filepath.Join(mnt, "var/log/llin.log")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return ""
	}
	data, err := os.ReadFile(logPath)
	if err != nil || os.WriteFile(dst, data, 0o600) != nil {
		return ""
	}
	return "/var/log/llin.log"
}

func isMounted(path string) bool {
	return exec.Command("findmnt", "--mountpoint", path).Run() == nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

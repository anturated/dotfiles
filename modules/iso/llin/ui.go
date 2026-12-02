package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
)

// ansi colors only, this runs on a bare tty
var (
	white = lipgloss.Color("15")
	grey  = lipgloss.Color("8")
	green = lipgloss.Color("2")
	red   = lipgloss.Color("1")

	whiteText = lipgloss.NewStyle().Foreground(white)
	greyText  = lipgloss.NewStyle().Foreground(grey)
	redText   = lipgloss.NewStyle().Foreground(red)
)

const lineWidth = 50

func theme() *huh.Theme {
	t := huh.ThemeBase16()

	t.Focused.Title = t.Focused.Title.Foreground(white).Bold(true)
	t.Focused.NoteTitle = t.Focused.NoteTitle.Foreground(white).Bold(true)
	t.Focused.Description = t.Focused.Description.Foreground(grey)
	t.Focused.Option = t.Focused.Option.Foreground(grey)
	t.Focused.UnselectedOption = t.Focused.UnselectedOption.Foreground(grey)
	t.Focused.SelectSelector = t.Focused.SelectSelector.Foreground(green)
	t.Focused.MultiSelectSelector = t.Focused.MultiSelectSelector.Foreground(green)
	t.Focused.SelectedOption = t.Focused.SelectedOption.Foreground(green)
	t.Focused.SelectedPrefix = t.Focused.SelectedPrefix.Foreground(green)
	t.Focused.FocusedButton = t.Focused.FocusedButton.Foreground(lipgloss.Color("0")).Background(white)
	t.Focused.BlurredButton = t.Focused.BlurredButton.Foreground(white).Background(lipgloss.Color("0"))

	// questions you're not on: current answer in white, the rest grey, nothing that looks clickable.
	// note: no underline, the linux console draws it as cyan
	t.Blurred = t.Focused
	t.Blurred.Base = t.Blurred.Base.BorderStyle(lipgloss.HiddenBorder())
	t.Blurred.Card = t.Blurred.Base
	t.Blurred.Title = t.Blurred.Title.Foreground(grey).Bold(false)
	t.Blurred.NoteTitle = t.Blurred.NoteTitle.Foreground(grey).Bold(false)
	t.Blurred.NextIndicator = lipgloss.NewStyle()
	t.Blurred.PrevIndicator = lipgloss.NewStyle()
	t.Blurred.FocusedButton = t.Blurred.FocusedButton.UnsetBackground().Foreground(white)
	t.Blurred.BlurredButton = t.Blurred.BlurredButton.UnsetBackground().Foreground(grey)
	t.Blurred.SelectSelector = t.Blurred.SelectSelector.Foreground(grey)
	t.Blurred.MultiSelectSelector = t.Blurred.MultiSelectSelector.Foreground(grey)
	t.Blurred.SelectedOption = t.Blurred.SelectedOption.Foreground(white)
	t.Blurred.SelectedPrefix = t.Blurred.SelectedPrefix.Foreground(white)

	t.Group.Title = t.Focused.Title
	t.Group.Description = t.Focused.Description

	return t
}

func form(groups ...*huh.Group) error {
	return huh.NewForm(groups...).WithTheme(theme()).Run()
}

func fields(f ...huh.Field) error {
	return form(huh.NewGroup(f...))
}

func choose[T comparable](title, desc string, opts ...huh.Option[T]) (T, error) {
	var v T
	err := fields(huh.NewSelect[T]().
		Title(title).
		Description(desc).
		Options(opts...).
		Value(&v))
	return v, err
}

// a question with one answer isn't a question, it just gets logged
func chooseOrSkip[T comparable](what, title, desc string, opts ...huh.Option[T]) (T, error) {
	if len(opts) == 1 {
		picked(what, opts[0].Key)
		return opts[0].Value, nil
	}

	v, err := choose(title, desc, opts...)
	if err != nil {
		return v, err
	}
	for _, o := range opts {
		if o.Value == v {
			picked(what, o.Key)
		}
	}
	return v, nil
}

func confirm(title, desc string, def bool) (bool, error) {
	v := def
	err := fields(huh.NewConfirm().
		Title(title).
		Description(desc).
		Affirmative("Yes").
		Negative("No").
		Value(&v))
	return v, err
}

// output columns: 0 is "•" on separators, ">" on warnings and errors, a spinner while working.
// 1 is always a space, text starts at 2.

func say(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	logf("%s", msg)
	fmt.Println("  " + msg)
}

// echoes an answer right after it's given, so the screen and the log show what was picked
func picked(what, value string) {
	say("%s: %s", strings.ToUpper(what[:1])+what[1:], value)
}

func warn(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	logf("warn: %s", msg)
	fmt.Println("> " + msg)
}

func errorLine(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	logf("error: %s", msg)
	fmt.Println(redText.Render("> " + msg))
}

// • ─────────── Title ─────────── •
func section(title string) {
	logf("== %s ==", title)
	fmt.Println(greyText.Render(rule(title)))
}

var ended bool

// the empty separator closes llin's output, nothing gets printed after it
func end() {
	if ended {
		return
	}
	ended = true
	fmt.Println(greyText.Render(rule("")))
}

func rule(title string) string {
	if title == "" {
		return "• " + strings.Repeat("─", lineWidth-4) + " •"
	}

	title = " " + title + " "
	fill := lineWidth - 4 - len([]rune(title))
	left := fill / 2
	return "• " + strings.Repeat("─", left) + title + strings.Repeat("─", fill-left) + " •"
}

func banner() {
	section("Ceirios")
	fmt.Println(whiteText.Render("  Welcome to Ceirios! (installer)"))
	fmt.Println(greyText.Render("  Press Ctrl+C to cancel at any point before the install starts."))
}

// gum's minidot. the console font has no braille, so the tty gets the classic one.
var spinFrames = func() []string {
	if os.Getenv("TERM") == "linux" {
		return []string{"|", "/", "-", "\\"}
	}
	return []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
}()

func isTerminal() bool {
	st, err := os.Stdout.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// spins in column 0 while f runs, leaves "  msg: done" behind.
// note: f must not print, it'd tear up the spinner line
func spin(msg string, f func() error) error {
	logf("%s", msg)
	if verbose || !isTerminal() {
		fmt.Println("  " + msg)
		return f()
	}

	stop := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for i := 0; ; i++ {
			fmt.Printf("\r%s %s", spinFrames[i%len(spinFrames)], msg)
			select {
			case <-stop:
				return
			case <-tick.C:
			}
		}
	}()

	err := f()
	close(stop)
	<-stopped

	status := "done"
	if err != nil {
		status = "failed"
	}
	fmt.Printf("\r\033[K  %s: %s\n", msg, status)
	return err
}

func cancelled() {
	say("Cancelled. Run llin again whenever.")
	end()
	os.Exit(1)
}

func fail(err error) {
	logf("fatal: %v", err)
	errorLine("Something broke!")
	for _, l := range strings.Split(strings.TrimRight(err.Error(), "\n"), "\n") {
		fmt.Println("  " + l)
	}
	if current != nil && current.profilesDone && current.isNew() {
		warn("Preset number: %s", encodeSeed(current))
		say("Pick \"Enter preset number\" next time to skip the setup questions.")
	}
	say("Full log: %s", logPath)
	if saved := saveLogToTarget(); saved != "" {
		say("Also copied to the new system: %s", saved)
	}
	say("Run llin again to retry, it can pick up where it stopped.")
	end()
	os.Exit(1)
}

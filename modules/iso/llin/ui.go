package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
)

// ansi colors only, this runs on a bare tty
var (
	white  = lipgloss.Color("15")
	grey   = lipgloss.Color("8")
	green  = lipgloss.Color("2")
	red    = lipgloss.Color("1")
	yellow = lipgloss.Color("3")

	whiteText  = lipgloss.NewStyle().Foreground(white)
	greyText   = lipgloss.NewStyle().Foreground(grey)
	redText    = lipgloss.NewStyle().Foreground(red).Bold(true)
	yellowText = lipgloss.NewStyle().Foreground(yellow)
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

	t.Blurred = t.Focused
	t.Blurred.Base = t.Blurred.Base.BorderStyle(lipgloss.HiddenBorder())
	t.Blurred.Card = t.Blurred.Base
	t.Blurred.Title = t.Blurred.Title.Foreground(grey).Bold(false)
	t.Blurred.NoteTitle = t.Blurred.NoteTitle.Foreground(grey).Bold(false)
	t.Blurred.NextIndicator = lipgloss.NewStyle()
	t.Blurred.PrevIndicator = lipgloss.NewStyle()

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

func say(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	logf("%s", msg)
	fmt.Println("  " + msg)
}

func warn(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	logf("warn: %s", msg)
	fmt.Println(yellowText.Render("! " + msg))
}

// • ─────────── Title ─────────── •
func section(title string) {
	logf("== %s ==", title)
	fmt.Println(greyText.Render(rule(title)))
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
	fmt.Println(greyText.Render(rule("Ceirios")))
	fmt.Println(whiteText.Render("  Welcome to Ceirios! (installer)"))
	fmt.Println(greyText.Render("  Press Ctrl+C to cancel at any point before the install starts."))
}

// boxed text for stuff people should write down or copy
func box(title string, lines ...string) {
	fmt.Println(greyText.Render(rule(title)))
	for _, l := range lines {
		fmt.Println("  " + whiteText.Render(l))
	}
	fmt.Println(greyText.Render(rule("")))
}

func fail(err error) {
	logf("fatal: %v", err)
	fmt.Println()
	fmt.Println(redText.Render("  Something broke:"))
	for _, l := range strings.Split(err.Error(), "\n") {
		fmt.Println("  " + l)
	}
	fmt.Println()
	say("Full log: %s", logPath)
	if saved := saveLogToTarget(); saved != "" {
		say("Also copied to the new system: %s", saved)
	}
	say("Run llin again to retry, it can pick up where it stopped.")
	os.Exit(1)
}

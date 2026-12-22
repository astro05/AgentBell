// SPDX-License-Identifier: MIT

package phone

import (
	"context"
	"errors"
	"strings"
)

// This file holds the dialogs of macOS and Linux (D10). They are programs of the desktop, run
// with the texts as arguments and never as script or shell source, so they build and are tested
// on every OS; os_<goos>.go picks the one of the machine.

// runner is what these dialogs use of the machine; tests give their own (AC-21).
type runner struct {
	// run runs argv to its end or ctx's, with stdin as its input and environ added to its
	// environment, and gives what it printed and its exit code.
	run      func(ctx context.Context, argv []string, stdin string, environ []string) (stdout string, exit int, err error)
	lookPath func(name string) (string, error)
	start    func(argv []string) error // starts a program that outlives this one
	exe      string                    // this program
}

// body is what a dialog without a field for the name shows.
func body(text, name, note string) string {
	b := labelName + ": " + name + "\n\n" + strings.TrimRight(text, "\n")
	if note != "" {
		b += "\n\n" + note
	}
	return b
}

// nameVar hands the Channel name to osascript: a process's arguments can be read by every user
// of the machine, its environment only by its own (INV-03).
const nameVar = "AGENTBELL_PHONE_NAME"

// macScript shows the window on macOS. Its items are the text and the note, and the name comes
// in nameVar; they are data to it, never source. Closing gives no output: `cancel button` ends
// the script.
const macScript = `on run argv
	set shown to "Channel name: " & (system attribute "AGENTBELL_PHONE_NAME") & return & return & (item 1 of argv)
	if (item 2 of argv) is not "" then set shown to shown & return & (item 2 of argv)
	set answer to display dialog shown with title "AgentBell: Phone alerts" buttons {"New name…", "Copy", "Close"} default button "Close" cancel button "Close"
	return button returned of answer
end run`

// macConfirm asks the question in item 1.
const macConfirm = `on run argv
	set answer to display dialog (item 1 of argv) with title "AgentBell: Phone alerts" buttons {"No", "Yes"} default button "No" cancel button "No"
	return button returned of answer
end run`

// macDialog is the window on macOS: osascript's display dialog.
type macDialog struct {
	sys  runner
	tool string // osascript
}

func newMacDialog(sys runner) (Dialog, error) {
	tool, err := sys.lookPath("osascript")
	if err != nil {
		return nil, errNoDialog
	}
	return macDialog{sys, tool}, nil
}

func (d macDialog) Show(text, name, note string) (Action, error) {
	out, _, err := d.sys.run(context.Background(), []string{d.tool, "-e", macScript, strings.TrimRight(text, "\n"), note}, "",
		[]string{nameVar + "=" + name})
	if err != nil {
		return ActionClose, err
	}
	return picked(out), nil
}

func (d macDialog) Confirm(question string) (bool, error) {
	out, _, err := d.sys.run(context.Background(), []string{d.tool, "-e", macConfirm, question}, "", nil)
	return strings.TrimSpace(out) == "Yes", err
}

// picked is the action of the button whose label a dialog program printed.
func picked(out string) Action {
	switch strings.TrimSpace(out) {
	case ButtonCopy:
		return ActionCopy
	case ButtonNew:
		return ActionNew
	}
	return ActionClose
}

// The terminals the window falls back to on Linux, in order, with the words that come before
// the command: the ones the Tray's Run doctor tries (SPEC-Tray-001 D11).
var terminals = [][]string{
	{"x-terminal-emulator", "-e"},
	{"gnome-terminal", "--"},
	{"konsole", "-e"},
	{"xfce4-terminal", "-x"},
	{"kitty"},
	{"wezterm", "start", "--"},
	{"alacritty", "-e"},
	{"xterm", "-e"},
}

// newLinuxDialog is the window on Linux: zenity, else kdialog, else a terminal that runs
// `agentbell phone --pause` (Q3). With none of them there is no window.
func newLinuxDialog(sys runner) (Dialog, error) {
	if tool, err := sys.lookPath("zenity"); err == nil {
		return zenity{sys, tool}, nil
	}
	if tool, err := sys.lookPath("kdialog"); err == nil {
		return kdialog{sys, tool}, nil
	}
	for _, term := range terminals {
		if tool, err := sys.lookPath(term[0]); err == nil {
			return terminal{sys, append([]string{tool}, term[1:]...)}, nil
		}
	}
	return nil, errNoDialog
}

type zenity struct {
	sys  runner
	tool string
}

func (d zenity) Show(text, name, note string) (Action, error) {
	// An extra button prints its label and exits 1; Close and the close box print nothing.
	out, _, err := d.sys.run(context.Background(), []string{
		d.tool, "--info", "--no-markup", "--title", WindowTitle, "--text", body(text, name, note),
		"--ok-label", ButtonClose, "--extra-button", ButtonCopy, "--extra-button", ButtonNew,
	}, "", nil)
	if err != nil {
		return ActionClose, err
	}
	return picked(out), nil
}

func (d zenity) Confirm(question string) (bool, error) {
	_, exit, err := d.sys.run(context.Background(), []string{d.tool, "--question", "--no-markup", "--title", WindowTitle, "--text", question}, "", nil)
	return err == nil && exit == 0, err
}

type kdialog struct {
	sys  runner
	tool string
}

// kdialog's exit codes for Yes, No and Cancel.
const (
	kdialogYes = 0
	kdialogNo  = 1
)

func (d kdialog) Show(text, name, note string) (Action, error) {
	_, exit, err := d.sys.run(context.Background(), []string{
		d.tool, "--title", WindowTitle, "--yesnocancel", body(text, name, note),
		"--yes-label", ButtonCopy, "--no-label", ButtonNew, "--cancel-label", ButtonClose,
	}, "", nil)
	switch {
	case err != nil:
		return ActionClose, err
	case exit == kdialogYes:
		return ActionCopy, nil
	case exit == kdialogNo:
		return ActionNew, nil
	}
	return ActionClose, nil
}

func (d kdialog) Confirm(question string) (bool, error) {
	_, exit, err := d.sys.run(context.Background(), []string{d.tool, "--title", WindowTitle, "--warningyesno", question}, "", nil)
	return err == nil && exit == kdialogYes, err
}

// terminal is the window on a Linux desktop without a dialog program: a terminal that shows
// `agentbell phone`, where the name is copied by hand and the text names the command that makes
// a new one.
type terminal struct {
	sys  runner
	argv []string // the terminal and the words before the command
}

func (d terminal) Show(string, string, string) (Action, error) {
	return ActionClose, d.sys.start(append(append([]string{}, d.argv...), d.sys.exe, "phone", "--pause"))
}

func (d terminal) Confirm(string) (bool, error) { return false, nil }

// errNoClipboard is a machine with no clipboard program.
var errNoClipboard = errors.New("phone: no clipboard program found")

// copyWith puts text on the clipboard with the first of tools that is on PATH and does it; each
// is a program and its arguments, and takes the text as its input. It ends by ctx's end.
func copyWith(ctx context.Context, sys runner, text string, tools ...[]string) error {
	failed := errNoClipboard
	for _, argv := range tools {
		tool, err := sys.lookPath(argv[0])
		if err != nil {
			continue
		}
		_, exit, err := sys.run(ctx, append([]string{tool}, argv[1:]...), text, nil)
		if err == nil && exit == 0 {
			return nil
		}
		// The next one may work where this one doesn't: wl-copy in a session that is not Wayland.
		failed = errors.New("phone: " + argv[0] + " failed")
	}
	return failed
}

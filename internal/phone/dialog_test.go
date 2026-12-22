// SPDX-License-Identifier: MIT

package phone_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/phone"
)

// desktop is a machine with some programs on PATH, which answer as its test says.
type desktop struct {
	programs []string
	answer   func(argv []string) (stdout string, exit int)

	ran      [][]string
	inputs   []string
	environs [][]string
	started  [][]string
}

func (d *desktop) runner() phone.Runner {
	return phone.Runner{
		Run: func(_ context.Context, argv []string, stdin string, environ []string) (string, int, error) {
			d.ran, d.inputs, d.environs = append(d.ran, argv), append(d.inputs, stdin), append(d.environs, environ)
			if d.answer == nil {
				return "", 0, nil
			}
			out, exit := d.answer(argv)
			return out, exit, nil
		},
		LookPath: func(name string) (string, error) {
			if slices.Contains(d.programs, name) {
				return "/usr/bin/" + name, nil
			}
			return "", errors.New(name + ": not found")
		},
		Start: func(argv []string) error {
			d.started = append(d.started, argv)
			return nil
		},
		Exe: "/opt/agentbell",
	}
}

func TestDialogs(t *testing.T) {
	const (
		text = "1. Install.\n2. Type & keep <this> name.\n"
		name = "ab-7f3k-9q2x-w4m8"
		note = "Copied."
		body = "Channel name: ab-7f3k-9q2x-w4m8\n\n1. Install.\n2. Type & keep <this> name.\n\nCopied."
	)
	// picks shows the dialog once for each answer of the program, and returns what was picked.
	picks := func(t *testing.T, d *desktop, dialog phone.Dialog, answers []func([]string) (string, int)) []phone.Action {
		t.Helper()
		var actions []phone.Action
		for _, answer := range answers {
			d.answer = answer
			action, err := dialog.Show(text, name, note)
			if err != nil {
				t.Fatal(err)
			}
			actions = append(actions, action)
		}
		return actions
	}
	says := func(out string, exit int) func([]string) (string, int) {
		return func([]string) (string, int) { return out, exit }
	}
	all := []phone.Action{phone.ActionCopy, phone.ActionNew, phone.ActionClose}

	t.Run("SPEC-Alert-002-AC-21 macOS: osascript, with the texts as arguments after a fixed script", func(t *testing.T) {
		d := &desktop{programs: []string{"osascript"}}
		dialog, err := phone.NewMacDialog(d.runner())
		if err != nil {
			t.Fatal(err)
		}
		got := picks(t, d, dialog, []func([]string) (string, int){says("Copy\n", 0), says("New name…\n", 0), says("", 1)})
		if !reflect.DeepEqual(got, all) {
			t.Errorf("picked %v; want %v", got, all)
		}
		want := []string{"/usr/bin/osascript", "-e", phone.MacScript, "1. Install.\n2. Type & keep <this> name.", note}
		if !reflect.DeepEqual(d.ran[0], want) {
			t.Errorf("osascript got\n%q\nwant\n%q", d.ran[0], want)
		}
		// The name is in no argument, which every user of the machine can read: it comes in the
		// environment (INV-03).
		if !reflect.DeepEqual(d.environs[0], []string{phone.NameVar + "=" + name}) || strings.Contains(strings.Join(d.ran[0], " "), name) {
			t.Errorf("the name went as arguments %q, environment %q", d.ran[0], d.environs[0])
		}
		if !strings.Contains(phone.MacScript, `system attribute "`+phone.NameVar+`"`) {
			t.Errorf("the script doesn't read %s:\n%s", phone.NameVar, phone.MacScript)
		}
		if strings.Contains(phone.MacScript, name) || !strings.Contains(phone.MacScript, `buttons {"New name…", "Copy", "Close"}`) {
			t.Errorf("the script:\n%s", phone.MacScript)
		}
		d.answer = says("Yes\n", 0)
		yes, _ := dialog.Confirm("Make a new one?")
		d.answer = says("", 1)
		no, _ := dialog.Confirm("Make a new one?")
		if !yes || no {
			t.Errorf("Confirm: %v, %v; want true, false", yes, no)
		}
		if last := d.ran[len(d.ran)-1]; !reflect.DeepEqual(last, []string{"/usr/bin/osascript", "-e", phone.MacConfirm, "Make a new one?"}) {
			t.Errorf("the question went as %q", last)
		}
		if _, err := phone.NewMacDialog((&desktop{}).runner()); err == nil {
			t.Error("a Mac without osascript has a dialog")
		}
	})

	t.Run("SPEC-Alert-002-AC-21 Linux: zenity first", func(t *testing.T) {
		d := &desktop{programs: []string{"zenity", "kdialog", "konsole"}}
		dialog, err := phone.NewLinuxDialog(d.runner())
		if err != nil {
			t.Fatal(err)
		}
		got := picks(t, d, dialog, []func([]string) (string, int){says("Copy\n", 1), says("New name…\n", 1), says("", 0)})
		if !reflect.DeepEqual(got, all) {
			t.Errorf("picked %v; want %v", got, all)
		}
		want := []string{"/usr/bin/zenity", "--info", "--no-markup", "--title", "AgentBell: Phone alerts", "--text", body,
			"--ok-label", "Close", "--extra-button", "Copy", "--extra-button", "New name…"}
		if !reflect.DeepEqual(d.ran[0], want) {
			t.Errorf("zenity got\n%q\nwant\n%q", d.ran[0], want)
		}
		d.answer = says("", 0)
		yes, _ := dialog.Confirm("Make a new one?")
		d.answer = says("", 1)
		no, _ := dialog.Confirm("Make a new one?")
		if !yes || no {
			t.Errorf("Confirm: %v, %v; want true, false", yes, no)
		}
		if last := d.ran[len(d.ran)-1]; !slices.Contains(last, "--question") || !slices.Contains(last, "--no-markup") || last[len(last)-1] != "Make a new one?" {
			t.Errorf("the question went as %q", last)
		}
	})

	t.Run("SPEC-Alert-002-AC-21 Linux: kdialog, then a terminal, then nothing", func(t *testing.T) {
		d := &desktop{programs: []string{"kdialog", "konsole"}}
		dialog, err := phone.NewLinuxDialog(d.runner())
		if err != nil {
			t.Fatal(err)
		}
		got := picks(t, d, dialog, []func([]string) (string, int){says("", 0), says("", 1), says("", 2)})
		if !reflect.DeepEqual(got, all) {
			t.Errorf("picked %v; want %v", got, all)
		}
		want := []string{"/usr/bin/kdialog", "--title", "AgentBell: Phone alerts", "--yesnocancel", body,
			"--yes-label", "Copy", "--no-label", "New name…", "--cancel-label", "Close"}
		if !reflect.DeepEqual(d.ran[0], want) {
			t.Errorf("kdialog got\n%q\nwant\n%q", d.ran[0], want)
		}

		d.answer = says("", 0)
		yes, _ := dialog.Confirm("Make a new one?")
		d.answer = says("", 1)
		no, _ := dialog.Confirm("Make a new one?")
		if last := d.ran[len(d.ran)-1]; !yes || no || !reflect.DeepEqual(last, []string{"/usr/bin/kdialog", "--title", "AgentBell: Phone alerts", "--warningyesno", "Make a new one?"}) {
			t.Errorf("Confirm: %v, %v, asked as %q", yes, no, last)
		}

		d = &desktop{programs: []string{"konsole"}}
		dialog, err = phone.NewLinuxDialog(d.runner())
		if err != nil {
			t.Fatal(err)
		}
		action, err := dialog.Show(text, name, note)
		if action != phone.ActionClose || err != nil {
			t.Errorf("a terminal: %s, %v; want close", action, err)
		}
		if want := [][]string{{"/usr/bin/konsole", "-e", "/opt/agentbell", "phone", "--pause"}}; !reflect.DeepEqual(d.started, want) || len(d.ran) != 0 {
			t.Errorf("started %q, ran %q; want %q started", d.started, d.ran, want)
		}

		if _, err := phone.NewLinuxDialog((&desktop{}).runner()); err == nil {
			t.Error("a desktop with no dialog program and no terminal has a dialog")
		}
	})

	t.Run("SPEC-Alert-002-AC-21 the clipboard: the first program there is gets the name as its input", func(t *testing.T) {
		tools := [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}}
		ctx := context.Background()
		d := &desktop{programs: []string{"xclip", "xsel"}}
		if err := phone.CopyWith(ctx, d.runner(), name, tools...); err != nil {
			t.Fatal(err)
		}
		if want := [][]string{{"/usr/bin/xclip", "-selection", "clipboard"}}; !reflect.DeepEqual(d.ran, want) || d.inputs[0] != name {
			t.Errorf("ran %q with input %q; want %q with the name", d.ran, d.inputs, want)
		}
		if strings.Contains(strings.Join(d.ran[0], " "), name) {
			t.Errorf("the name is an argument of %q", d.ran[0])
		}
		// One that fails (wl-copy in a session that isn't Wayland) lets the next one try.
		d = &desktop{programs: []string{"wl-copy", "xsel"}, answer: func(argv []string) (string, int) {
			if strings.HasSuffix(argv[0], "wl-copy") {
				return "", 1
			}
			return "", 0
		}}
		if err := phone.CopyWith(ctx, d.runner(), name, tools...); err != nil || len(d.ran) != 2 {
			t.Errorf("after a failing wl-copy: %v, ran %q; want xsel to do it", err, d.ran)
		}
		d = &desktop{programs: []string{"xsel"}, answer: says("", 1)}
		if err := phone.CopyWith(ctx, d.runner(), name, tools...); err == nil {
			t.Error("a clipboard program that failed gave no error")
		}
		if err := phone.CopyWith(ctx, (&desktop{}).runner(), name, tools...); err == nil {
			t.Error("a machine with no clipboard program gave no error")
		}
	})
}

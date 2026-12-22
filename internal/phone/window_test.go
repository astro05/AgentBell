// SPDX-License-Identifier: MIT

package phone_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/phone"
)

// showing is what a dialog was asked to show.
type showing struct{ text, name, note string }

// scripted is a dialog whose user picks actions, and answers the questions, in order.
type scripted struct {
	actions  []phone.Action
	confirms []bool
	gone     bool // the dialog can't be shown, once the actions are used up

	shown     []showing
	questions []string
	onShow    func(showing) // what the test looks at while the dialog is up
}

func (d *scripted) Show(text, name, note string) (phone.Action, error) {
	now := showing{text, name, note}
	d.shown = append(d.shown, now)
	if d.onShow != nil {
		d.onShow(now)
	}
	if len(d.shown) > len(d.actions) {
		if d.gone {
			return "", errors.New("the dialog can't be shown")
		}
		return phone.ActionClose, nil
	}
	return d.actions[len(d.shown)-1], nil
}

func (d *scripted) Confirm(question string) (bool, error) {
	d.questions = append(d.questions, question)
	answer := d.confirms[0]
	d.confirms = d.confirms[1:]
	return answer, nil
}

func TestWindow(t *testing.T) {
	const old = "ab-7f3k-9q2x-w4m8"

	t.Run("SPEC-Alert-002-AC-19 the window is a loop: copy, new name, close", func(t *testing.T) {
		dialog := &scripted{
			actions:  []phone.Action{phone.ActionCopy, phone.ActionNew, phone.ActionNew, phone.ActionClose},
			confirms: []bool{true, false},
		}
		m := &machine{dialog: dialog}
		m.write(t, `{"phone": {"channel": "`+old+`"}}`)
		var copied, storedAtThird string
		dialog.onShow = func(showing) {
			switch len(dialog.shown) {
			case 2:
				copied = m.clipboard
			case 3:
				storedAtThird = m.setting(t, "phone.channel")
			}
		}
		got := m.run(t, "phone", "window")
		if got.exit != 0 || got.stdout != "" || got.stderr != "" {
			t.Fatalf("phone window: exit %d, stdout %q, stderr %q", got.exit, got.stdout, got.stderr)
		}
		if len(dialog.shown) != 4 {
			t.Fatalf("the dialog was shown %d times; want 4", len(dialog.shown))
		}
		first := dialog.shown[0]
		if first.name != old || first.note != "" {
			t.Errorf("first: %+v", first)
		}
		has(t, "the window's text", first.text, steps...)
		if copied != old || dialog.shown[1].note != "Copied." || dialog.shown[1].name != old {
			t.Errorf("after copy: the clipboard holds %q, shown %+v", copied, dialog.shown[1])
		}
		fresh := dialog.shown[2].name
		if fresh == old || !shape.MatchString(fresh) || storedAtThird != fresh {
			t.Errorf("after a confirmed new name: shown %q, stored %q (old %q)", fresh, storedAtThird, old)
		}
		has(t, "the note", dialog.shown[2].note, "Subscribe to the new name on your phone")
		if dialog.shown[3].name != fresh || m.setting(t, "phone.channel") != fresh {
			t.Errorf("after a declined new name: shown %q, stored %q; want %q", dialog.shown[3].name, m.setting(t, "phone.channel"), fresh)
		}
		if len(dialog.questions) != 2 || !strings.Contains(dialog.questions[0], "Make a new Channel name?") {
			t.Errorf("the questions: %q", dialog.questions)
		}
		if len(m.requests) != 0 {
			t.Errorf("the window sent %d requests", len(m.requests))
		}

		// A window that can't be shown is not a window the user closed: the command says so.
		away := &machine{dialog: &scripted{gone: true}}
		if got := away.run(t, "phone", "window"); got.exit != 1 || !strings.Contains(got.stderr, "(E_PHONE_WINDOW)") {
			t.Errorf("a dialog that can't be shown: exit %d, stderr %q; want E_PHONE_WINDOW", got.exit, got.stderr)
		}
	})

	t.Run("SPEC-Alert-002-AC-20 window --on turns Phone alerts on and sends the test", func(t *testing.T) {
		dialog := &scripted{}
		m := &machine{dialog: dialog}
		got := m.run(t, "phone", "window", "--on")
		name := m.setting(t, "phone.channel")
		if got.exit != 0 || got.stdout+got.stderr != "" || !shape.MatchString(name) || m.setting(t, "phone.enabled") != "true" {
			t.Fatalf("window --on: exit %d, output %q, file:\n%s", got.exit, got.stdout+got.stderr, m.file(t))
		}
		if len(m.requests) != 1 || sent(t, m.requests[0]).Title != "AgentBell: test" || sent(t, m.requests[0]).Topic != name {
			t.Errorf("the test message: %d requests", len(m.requests))
		}
		if len(dialog.shown) != 1 || dialog.shown[0].name != name || dialog.shown[0].note != "A test alert was sent to this name." {
			t.Errorf("shown: %+v", dialog.shown)
		}

		failing := &scripted{}
		m = &machine{dialog: failing, do: func() (int, error) { return 0, context.DeadlineExceeded }}
		if got := m.run(t, "phone", "window", "--on"); got.exit != 0 || m.setting(t, "phone.enabled") != "true" {
			t.Errorf("window --on with a failing send: exit %d", got.exit)
		}
		if len(failing.shown) != 1 || failing.shown[0].note != "The test alert could not be sent (E_PHONE_SEND)." {
			t.Errorf("shown: %+v", failing.shown)
		}

		// A server other than the default is named in the second step.
		other := &scripted{}
		m = &machine{dialog: other}
		m.write(t, `{"phone": {"server": "https://ntfy.example.org"}}`)
		m.run(t, "phone", "window")
		has(t, "the window's text", other.shown[0].text, "2. In the app, tap + and type this name, and set the server to https://ntfy.example.org.")

		none := &machine{}
		got = none.run(t, "phone", "window", "--on")
		if got.exit != 1 || !strings.Contains(got.stderr, "(E_PHONE_WINDOW)") || !strings.Contains(got.stderr, "'agentbell phone'") {
			t.Errorf("no dialog: exit %d, stderr %q", got.exit, got.stderr)
		}
		if len(none.requests) != 0 || none.file(t) != "" {
			t.Errorf("without a window, %d requests were sent and the file is:\n%s", len(none.requests), none.file(t))
		}
	})
}

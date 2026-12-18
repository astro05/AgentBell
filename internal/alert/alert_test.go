// SPDX-License-Identifier: MIT

package alert_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
)

// scriptedNotifier is a notifier that ends as told, and notes what it was asked to show.
type scriptedNotifier struct {
	name  string
	err   error
	shown *[]alert.Notification
}

func (n scriptedNotifier) Name() string { return n.name }

func (n scriptedNotifier) Show(_ context.Context, what alert.Notification) error {
	*n.shown = append(*n.shown, what)
	return n.err
}

// hangingNotifier is a notifier that never ends by itself: it runs until its context does.
type hangingNotifier struct{}

func (hangingNotifier) Name() string { return "hanging" }

func (hangingNotifier) Show(ctx context.Context, _ alert.Notification) error {
	<-ctx.Done()
	return context.Cause(ctx)
}

// The records of _alert's two parts are written as each part ends: their order is not fixed.
func sorted(log []string) []string {
	log = slices.Clone(log)
	slices.Sort(log)
	return log
}

const (
	notificationsOn = `{"desktopNotification": {"enabled": true}}`

	soundPlayed = "level=info cmd=alert agent=codex event=done outcome=sound-played:pw-play code="
)

func TestBackgroundAlertNotification(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-30 _alert shows a Desktop notification only when they are on, and the Sound plays whatever comes of it", func(t *testing.T) {
		failure := errors.New("the notification service said no")
		for _, tc := range []struct {
			name      string
			config    string
			notifiers func(shown *[]alert.Notification) []alert.Notifier
			wantShown int
			wantLog   []string
		}{
			{"no configuration file", "",
				func(shown *[]alert.Notification) []alert.Notifier {
					return []alert.Notifier{scriptedNotifier{"D-Bus", nil, shown}}
				},
				0, []string{soundPlayed}},
			{"notifications on, a working notifier", notificationsOn,
				func(shown *[]alert.Notification) []alert.Notifier {
					return []alert.Notifier{scriptedNotifier{"D-Bus", nil, shown}}
				},
				1, []string{"level=info cmd=alert agent=codex event=done outcome=notification-shown:D-Bus code=", soundPlayed}},
			{"notifications on, a failing notifier", notificationsOn,
				func(shown *[]alert.Notification) []alert.Notifier {
					return []alert.Notifier{scriptedNotifier{"D-Bus", failure, shown}}
				},
				1, []string{"level=error cmd=alert agent=codex event=done outcome=notification-failed code=E_NOTIFIER", soundPlayed}},
			{"notifications on, no usable notifier", notificationsOn,
				func(*[]alert.Notification) []alert.Notifier { return nil },
				0, []string{"level=error cmd=alert agent=codex event=done outcome=notification-failed code=E_NOTIFIER", soundPlayed}},
		} {
			var played []string
			var shown []alert.Notification
			m := machine{
				config:    tc.config,
				players:   []alert.Player{scriptedPlayer{"pw-play", nil, &played}},
				notifiers: tc.notifiers(&shown),
			}

			got := m.run(t, "_alert", "--agent", "codex", "--event", "done")

			got.silent(t, tc.name)
			if len(shown) != tc.wantShown {
				t.Errorf("%s: the notifier was called %d times (%+v); want %d", tc.name, len(shown), shown, tc.wantShown)
			}
			if len(played) != 1 {
				t.Errorf("%s: the player was called %d times; want once", tc.name, len(played))
			}
			if !slices.Equal(sorted(got.log), tc.wantLog) {
				t.Errorf("%s: the log has %q; want %q", tc.name, sorted(got.log), tc.wantLog)
			}
			if strings.Contains(strings.Join(got.log, "\n"), failure.Error()) {
				t.Errorf("%s: the log carries the notifier's own words: %q", tc.name, got.log)
			}
		}
	})

	t.Run("SPEC-Alert-001-AC-30 a second notifier stands in when the first fails", func(t *testing.T) {
		var first, second []alert.Notification
		m := machine{config: notificationsOn, notifiers: []alert.Notifier{
			scriptedNotifier{"D-Bus", errors.New("no bus"), &first},
			scriptedNotifier{"notify-send", nil, &second},
		}}
		var played []string
		m.players = []alert.Player{scriptedPlayer{"pw-play", nil, &played}}

		got := m.run(t, "_alert", "--agent", "codex", "--event", "done")

		want := []string{"level=info cmd=alert agent=codex event=done outcome=notification-shown:notify-send code=", soundPlayed}
		if len(first) != 1 || len(second) != 1 || !slices.Equal(sorted(got.log), want) {
			t.Errorf("the notifiers were called %d and %d times, the log has %q; want once each and %q", len(first), len(second), sorted(got.log), want)
		}
	})

	t.Run("SPEC-Alert-001-AC-27 the notification names the Agent as its Integration does, and says what the Event is", func(t *testing.T) {
		codex := &fakeMapper{id: "codex", name: "Codex"}
		for _, tc := range []struct {
			args []string
			want alert.Notification
		}{
			{[]string{"--agent", "codex", "--event", "done"},
				alert.Notification{Key: "codex", Title: "Codex: finished", Body: "The agent finished its turn."}},
			{[]string{"--agent", "codex", "--event", "waiting", "--message", " Allow\tthe  command\n`rm -rf build`? "},
				alert.Notification{Key: "codex", Title: "Codex: needs your input", Body: "Allow the command `rm -rf build`?"}},
			{[]string{"--agent", "codex", "--event", "waiting"},
				alert.Notification{Key: "codex", Title: "Codex: needs your input", Body: "The agent is waiting for your input or permission."}},
			// A Message is shown for waiting only.
			{[]string{"--agent", "codex", "--event", "error", "--message", "not shown"},
				alert.Notification{Key: "codex", Title: "Codex: error", Body: "The agent stopped with an error."}},
			// An Agent without an Integration goes by its ID, and an Alert without an Agent by AgentBell's name.
			{[]string{"--agent", "my-agent", "--event", "done"},
				alert.Notification{Key: "my-agent", Title: "my-agent: finished", Body: "The agent finished its turn."}},
			{[]string{"--agent", "", "--event", "done"},
				alert.Notification{Title: "AgentBell: finished", Body: "The agent finished its turn."}},
		} {
			var shown []alert.Notification
			var played []string
			m := machine{
				config:    notificationsOn,
				mappers:   []alert.EventMapper{codex},
				players:   []alert.Player{scriptedPlayer{"pw-play", nil, &played}},
				notifiers: []alert.Notifier{scriptedNotifier{"D-Bus", nil, &shown}},
			}

			got := m.run(t, append([]string{"_alert"}, tc.args...)...)

			got.silent(t, strings.Join(tc.args, " "))
			if want := []alert.Notification{tc.want}; !slices.Equal(shown, want) {
				t.Errorf("%q: shown %+v; want %+v", tc.args, shown, want)
			}
			if log := strings.Join(got.log, "\n"); strings.Contains(log, "Allow") || strings.Contains(log, "not shown") {
				t.Errorf("%q: the Message is in the log: %q", tc.args, got.log)
			}
		}
	})

	t.Run("SPEC-Alert-001-AC-30 _alert --no-sound shows the notification and plays nothing", func(t *testing.T) {
		var shown []alert.Notification
		var played []string
		m := machine{
			config:    notificationsOn,
			players:   []alert.Player{scriptedPlayer{"pw-play", nil, &played}},
			notifiers: []alert.Notifier{scriptedNotifier{"D-Bus", nil, &shown}},
		}

		got := m.run(t, "_alert", "--agent", "codex", "--event", "done", "--no-sound")

		got.silent(t, "_alert --no-sound")
		want := []string{"level=info cmd=alert agent=codex event=done outcome=notification-shown:D-Bus code="}
		if len(played) != 0 || len(shown) != 1 || !slices.Equal(got.log, want) {
			t.Errorf("%d Sounds played, %d notifications shown, the log has %q; want none, one and %q", len(played), len(shown), got.log, want)
		}
	})

	t.Run("SPEC-Alert-001-AC-24 _alert ends at its deadline when its player and its notifier both hang", func(t *testing.T) {
		const deadline = 200 * time.Millisecond
		var until time.Time
		var late []alert.Notification
		started := time.Now()
		m := machine{
			config:   notificationsOn,
			deadline: deadline,
			players:  []alert.Player{hangingPlayer{&until}},
			// The one after a notifier that ran out of time is not tried: there is no time left.
			notifiers: []alert.Notifier{hangingNotifier{}, scriptedNotifier{"notify-send", nil, &late}},
		}

		got := m.run(t, "_alert", "--agent", "codex", "--event", "done")

		got.silent(t, "_alert")
		if took := time.Since(started); took > 2*time.Second {
			t.Errorf("_alert took %v; want it to end at its deadline of %v", took, deadline)
		}
		want := []string{
			"level=error cmd=alert agent=codex event=done outcome=notification-failed code=E_DEADLINE",
			"level=error cmd=alert agent=codex event=done outcome=sound-failed code=E_DEADLINE",
		}
		if !slices.Equal(sorted(got.log), want) || len(late) != 0 {
			t.Errorf("the log has %q, the next notifier was called %d times; want %q and no call", sorted(got.log), len(late), want)
		}
	})
}

func TestDispatchNotification(t *testing.T) {
	alertArgs := func(more ...string) [][]string {
		return [][]string{append([]string{"_alert", "--agent", "codex", "--event", "waiting"}, more...)}
	}
	// codex's Session with no place: a notification's click goes to it (D25).
	const session = "8796694bee986fd9"
	waiting := func(message string) alert.Request {
		return alert.Request{Agent: "codex", Event: alert.EventWaiting, Message: message}
	}

	t.Run("SPEC-Alert-001-AC-25 with no usable player and notifications on, the bell rings and _alert shows the notification alone", func(t *testing.T) {
		for _, bell := range []bool{true, false} {
			outcome, got := machine{config: notificationsOn, noPlayer: true, bell: bell}.dispatch(t, waiting(""))

			wantBells := 0
			if bell {
				wantBells = 1
			}
			wantLog := []string{"level=error cmd=notify agent=codex event=waiting outcome=handed-off code=E_NO_PLAYER"}
			if outcome != alert.OutcomeHandedOff || got.bells != wantBells || !slices.EqualFunc(got.started, alertArgs("--session", session, "--no-sound"), slices.Equal[[]string]) || !slices.Equal(got.log, wantLog) {
				t.Errorf("a terminal: %v: Dispatch returned %q, %d rings, started %q, log %q; want handed-off, %d rings, %q and %q",
					bell, outcome, got.bells, got.started, got.log, wantBells, alertArgs("--session", session, "--no-sound"), wantLog)
			}
		}

		// The Sound is off: no bell stands in for it, and _alert has nothing to leave out.
		outcome, got := machine{config: `{"sound": {"enabled": false}, "desktopNotification": {"enabled": true}}`, noPlayer: true, bell: true}.dispatch(t, waiting(""))
		if want := alertArgs("--session", session); outcome != alert.OutcomeHandedOff || got.bells != 0 || !slices.EqualFunc(got.started, want, slices.Equal[[]string]) {
			t.Errorf("the Sound off: Dispatch returned %q, %d rings, started %q; want handed-off, no ring and %q", outcome, got.bells, got.started, want)
		}
	})

	t.Run("SPEC-Alert-001-AC-41 the Message goes to _alert only when a notification will show it, trimmed, and never to the log", func(t *testing.T) {
		long := "SECRET-PAYLOAD-123 " + strings.Repeat("x", 500)

		// Notifications off: the Message stays in the foreground.
		_, got := machine{}.dispatch(t, waiting(long))
		if !slices.EqualFunc(got.started, alertArgs(), slices.Equal[[]string]) {
			t.Errorf("notifications off: started %q; want %q", got.started, alertArgs())
		}

		_, got = machine{config: notificationsOn}.dispatch(t, waiting(long))
		want := alertArgs("--message", "SECRET-PAYLOAD-123 "+strings.Repeat("x", 101)+"…", "--session", session)
		if !slices.EqualFunc(got.started, want, slices.Equal[[]string]) {
			t.Errorf("notifications on: started %q; want %q", got.started, want)
		}
		if strings.Contains(strings.Join(got.log, "\n"), "SECRET") {
			t.Errorf("the Message is in the log: %q", got.log)
		}

		// A Message of white space is none, and only waiting has one.
		_, got = machine{config: notificationsOn}.dispatch(t, waiting(" \n\t "))
		if want := alertArgs("--session", session); !slices.EqualFunc(got.started, want, slices.Equal[[]string]) {
			t.Errorf("an empty Message: started %q; want %q", got.started, want)
		}
		_, got = machine{config: notificationsOn}.dispatch(t, alert.Request{Agent: "codex", Event: alert.EventDone, Message: "for waiting only"})
		if want := [][]string{{"_alert", "--agent", "codex", "--event", "done", "--session", session}}; !slices.EqualFunc(got.started, want, slices.Equal[[]string]) {
			t.Errorf("a Message on done: started %q; want %q", got.started, want)
		}
	})
}

func TestBackgroundAlertOrigin(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-48 _alert refuses a terminal or place it doesn't know, and shows a project only as text", func(t *testing.T) {
		const notificationOnly = `{"sound": {"enabled": false}, "desktopNotification": {"enabled": true}}`
		// The project is short enough to be shown whole (40 runes), so it names a file in the
		// folder the test runs in: had a shell run it, the file would be there.
		pwned := "pwned-AC-48"
		for _, tc := range []struct {
			what  string
			flags []string
		}{
			{"an unknown terminal", []string{"--terminal", "Foo"}},
			{"a place that isn't hex", []string{"--place", "XYZ"}},
			{"a place in upper case", []string{"--place", "3FA9C2E1"}},
		} {
			var shown []alert.Notification
			m := machine{config: notificationOnly, notifiers: []alert.Notifier{scriptedNotifier{name: "fake", shown: &shown}}}
			got := m.run(t, append([]string{"_alert", "--agent", "codex", "--event", "done"}, tc.flags...)...)
			got.silent(t, tc.what)
			if len(shown) != 0 {
				t.Errorf("%s: %d notifications shown; want none", tc.what, len(shown))
			}
			if len(got.log) != 1 || !strings.Contains(got.log[0], "code=E_USAGE") {
				t.Errorf("%s: the log is %q; want one record with E_USAGE", tc.what, got.log)
			}
			for _, record := range got.log {
				if strings.Contains(record, tc.flags[1]) {
					t.Errorf("%s: the log record %q holds the value %q", tc.what, record, tc.flags[1])
				}
			}
		}

		project := "a$(touch " + pwned + ")"
		var shown []alert.Notification
		m := machine{config: notificationOnly, notifiers: []alert.Notifier{scriptedNotifier{name: "fake", shown: &shown}}}
		got := m.run(t, "_alert", "--agent", "codex", "--event", "done", "--project", project, "--terminal", "VS Code", "--place", "3fa9c2e1")
		got.silent(t, "a hostile project")
		want := alert.Notification{Key: "codex-3fa9c2e1", Title: "codex \u00b7 " + project + " in VS Code: finished", Body: "The agent finished its turn."}
		if len(shown) != 1 || shown[0] != want {
			t.Errorf("shown %+v; want %+v", shown, want)
		}
		if _, err := os.Stat(pwned); err == nil {
			_ = os.Remove(pwned)
			t.Errorf("%s exists: the project was run", pwned)
		}
		for _, record := range got.log {
			if strings.Contains(record, "touch") || strings.Contains(record, "VS Code") {
				t.Errorf("the log record %q holds the Origin", record)
			}
		}
	})
}

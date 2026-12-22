// SPDX-License-Identifier: MIT

package alert_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
)

// phoneOn is a config with Phone alerts on and a Channel name; rest are more settings.
func phoneOn(rest string) string {
	return `{"cooldownSeconds": 0, "phone": {"enabled": true, "channel": "ab-7f3k-9q2x-w4m8"}` + rest + `}`
}

// phones is a Deps.Phone that keeps what it was given, and reports as told.
type phones struct {
	mu      sync.Mutex
	calls   []alert.PhoneAlert
	outcome string // "": phone-sent
	code    string
}

func (p *phones) send(_ context.Context, _ cli.Env, a alert.PhoneAlert) (string, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, a)
	if p.outcome == "" {
		return "phone-sent", ""
	}
	return p.outcome, p.code
}

func TestPhoneAlert(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-67 an Alert has a Phone alert for the Events the user chose, with the Agent and the project", func(t *testing.T) {
		folder := filepath.Join(t.TempDir(), "my-app")
		var played []string
		sent := &phones{}
		m := machine{
			state:   t.TempDir(),
			mappers: []alert.EventMapper{&fakeMapper{id: "fake", name: "Fake Agent"}},
			players: []alert.Player{scriptedPlayer{"pw-play", nil, &played}},
			phone:   sent.send,
			config:  phoneOn(""),
		}
		// give hands the Alert to Dispatch and runs the background process Dispatch started.
		give := func(event alert.Event) []string {
			t.Helper()
			outcome, got := m.dispatch(t, alert.Request{Agent: "fake", Session: "s", Event: event, Message: "rm -rf / ?", Folder: folder})
			if outcome != alert.OutcomeHandedOff || len(got.started) != 1 {
				t.Fatalf("%s: Dispatch answered %s and started %d processes; want handed-off and one", event, outcome, len(got.started))
			}
			m.run(t, got.started[0]...).silent(t, "_alert for "+string(event))
			return got.started[0]
		}

		args := give(alert.EventWaiting)
		if at := slices.Index(args, "--project"); at < 0 || args[at+1] != "my-app" {
			t.Errorf("_alert's arguments %q have no --project my-app", args)
		}
		if slices.Contains(args, "--message") || slices.Contains(args, "--session") || strings.Contains(strings.Join(args, " "), "rm -rf") {
			t.Errorf("_alert's arguments %q carry the Message or the session; notifications are off", args)
		}
		if want := []alert.PhoneAlert{{Event: alert.EventWaiting, Agent: "Fake Agent", Project: "my-app"}}; !slices.Equal(sent.calls, want) {
			t.Fatalf("Deps.Phone got %+v; want %+v", sent.calls, want)
		}

		give(alert.EventDone) // phone.events.done is false by default: the Sound alone
		if len(sent.calls) != 1 {
			t.Errorf("a done Alert sent a Phone alert: %+v", sent.calls)
		}
		m.config = phoneOn(`, "events": {"done": true}`) // events.done is the Alert's own switch
		give(alert.EventDone)
		if len(sent.calls) != 1 {
			t.Errorf("a done Alert sent a Phone alert: %+v", sent.calls)
		}
		m.config = `{"cooldownSeconds": 0, "phone": {"enabled": true, "channel": "ab-7f3k-9q2x-w4m8", "events": {"done": true}}}`
		give(alert.EventDone)
		if want := (alert.PhoneAlert{Event: alert.EventDone, Agent: "Fake Agent", Project: "my-app"}); len(sent.calls) != 2 || sent.calls[1] != want {
			t.Errorf("with phone.events.done true, Deps.Phone got %+v; want a second call %+v", sent.calls, want)
		}
		if len(played) != 4 {
			t.Errorf("the Sound played %d times; want 4, once an Alert", len(played))
		}
	})

	t.Run("SPEC-Alert-001-AC-68 a slow or broken Phone alert holds up neither the Sound nor the process", func(t *testing.T) {
		var played []string
		var playedAt, returnedAt time.Time
		slow := func(ctx context.Context, _ cli.Env, _ alert.PhoneAlert) (string, string) {
			<-ctx.Done()
			returnedAt = time.Now()
			return "phone-failed", "E_PHONE_SEND"
		}
		m := machine{
			players:  []alert.Player{timedScripted{scriptedPlayer{"pw-play", nil, &played}, &playedAt}},
			phone:    slow,
			config:   phoneOn(""),
			deadline: 300 * time.Millisecond,
		}
		started := time.Now()
		got := m.run(t, "_alert", "--agent", "codex", "--event", "waiting")
		got.silent(t, "_alert")
		if took := time.Since(started); took > time.Second {
			t.Errorf("_alert took %s; want it back within a second", took)
		}
		if len(played) != 1 || !playedAt.Before(returnedAt) {
			t.Errorf("the player was asked %d times, at %s; Deps.Phone returned at %s: the Sound waited", len(played), playedAt, returnedAt)
		}
		want := []string{
			"level=info cmd=alert agent=codex event=waiting outcome=sound-played:pw-play code=",
			"level=warn cmd=alert agent=codex event=waiting outcome=phone-failed code=E_PHONE_SEND",
		}
		if !slices.Equal(sorted(got.log), want) {
			t.Errorf("the log has %q; want %q", sorted(got.log), want)
		}

		m.phone = func(context.Context, cli.Env, alert.PhoneAlert) (string, string) { panic("boom") }
		got = m.run(t, "_alert", "--agent", "codex", "--event", "waiting")
		got.silent(t, "_alert with a Deps.Phone that panics")
		log := sorted(got.log)
		if len(log) != 2 || !strings.HasPrefix(log[0], `level=error cmd=alert agent=codex event=waiting outcome="panic: boom`) ||
			!strings.Contains(strings.Join(got.log, "\n"), "code=E_INTERNAL") || !slices.Contains(log, want[0]) {
			t.Errorf("after a panic the log has %q; want the Sound's record and one with E_INTERNAL", log)
		}
	})

	t.Run("SPEC-Alert-001-AC-69 the Event, the Mute and the Cooldown stop a Phone alert; the Sound and notifications being off don't", func(t *testing.T) {
		const soundOff = `, "sound": {"enabled": false}`
		sent := &phones{}
		base := machine{phone: sent.send, noPlayer: true}
		request := alert.Request{Agent: "a", Session: "s", Event: alert.EventWaiting}

		m := base
		m.state, m.config = t.TempDir(), phoneOn(soundOff)
		outcome, got := m.dispatch(t, request)
		if outcome != alert.OutcomeHandedOff || len(got.started) != 1 || got.bells != 0 {
			t.Fatalf("the Sound and notifications off: %s, %d started, %d bells; want handed-off", outcome, len(got.started), got.bells)
		}
		if slices.Contains(got.started[0], "--no-sound") {
			t.Errorf("_alert's arguments %q: no bell stood in for a Sound nobody wanted", got.started[0])
		}
		ran := m.run(t, got.started[0]...)
		if want := []string{"level=info cmd=alert agent=a event=waiting outcome=phone-sent code="}; len(sent.calls) != 1 || !slices.Equal(ran.log[len(ran.log)-1:], want) {
			t.Errorf("_alert called Deps.Phone %d times and logged %q; want once and %q", len(sent.calls), ran.log, want)
		}

		for _, tc := range []struct {
			name, config string
			mute         bool
			noPhone      bool
			want         alert.Outcome
		}{
			{"events.waiting false", phoneOn(soundOff + `, "events": {"waiting": false}`), false, false, alert.OutcomeSkippedEventOff},
			{"a Mute of everything", phoneOn(soundOff), true, false, alert.OutcomeSkippedMuted},
			{"Deps.Phone nil", phoneOn(soundOff), false, true, alert.OutcomeSkippedDisabled},
			{"no Channel name", `{"phone": {"enabled": true}` + soundOff + `}`, false, false, alert.OutcomeSkippedDisabled},
			{"Phone alerts off", `{"phone": {"channel": "ab-7f3k-9q2x-w4m8"}` + soundOff + `}`, false, false, alert.OutcomeSkippedDisabled},
			{"phone.events.waiting false", `{"phone": {"enabled": true, "channel": "ab-7f3k-9q2x-w4m8", "events": {"waiting": false}}` + soundOff + `}`, false, false, alert.OutcomeSkippedDisabled},
		} {
			m := base
			m.state, m.config = t.TempDir(), tc.config
			if tc.noPhone {
				m.phone = nil
			}
			if tc.mute {
				if err := alert.SetMute(platform.Dirs{State: filepath.Join(m.state, "agentbell")}, "", "", time.Now().Add(time.Hour)); err != nil {
					t.Fatal(err)
				}
			}
			if outcome, got := m.dispatch(t, request); outcome != tc.want || len(got.started) != 0 {
				t.Errorf("%s: %s, %d started; want %s and nothing started", tc.name, outcome, len(got.started), tc.want)
			}
		}

		// The Cooldown: the second Alert of two close together has no Phone alert either.
		m = base
		m.state = t.TempDir()
		m.config = `{"cooldownSeconds": 30, "phone": {"enabled": true, "channel": "ab-7f3k-9q2x-w4m8"}` + soundOff + `}`
		first, _ := m.dispatch(t, request)
		second, got := m.dispatch(t, request)
		if first != alert.OutcomeHandedOff || second != alert.OutcomeSkippedCooldown || len(got.started) != 0 {
			t.Errorf("two Alerts within the Cooldown: %s, %s; want handed-off, skipped-cooldown", first, second)
		}

		// The Sound wanted, no player, notifications off: the bell rings, and _alert still goes
		// for the Phone alert, without the Sound.
		m = base
		m.state, m.config, m.bell = t.TempDir(), phoneOn(""), true
		outcome, got = m.dispatch(t, request)
		if outcome != alert.OutcomeHandedOff || got.bells != 1 || len(got.started) != 1 || !slices.Contains(got.started[0], "--no-sound") {
			t.Errorf("no player: %s, %d bells, started %q; want handed-off, the bell, and _alert --no-sound", outcome, got.bells, got.started)
		}
	})

	t.Run("SPEC-Alert-001-AC-70 the log has the outcome, and neither the Channel name nor the project", func(t *testing.T) {
		sent := &phones{}
		m := machine{state: t.TempDir(), phone: sent.send, config: phoneOn(`, "sound": {"enabled": false}`)}
		got := m.run(t, "_alert", "--agent", "fake", "--event", "waiting", "--project", "secret-project")
		got.silent(t, "_alert")
		if want := []string{"level=info cmd=alert agent=fake event=waiting outcome=phone-sent code="}; !slices.Equal(got.log, want) {
			t.Errorf("the log has %q; want %q", got.log, want)
		}
		if len(sent.calls) != 1 || sent.calls[0].Project != "secret-project" || sent.calls[0].Agent != "fake" {
			t.Errorf("Deps.Phone got %+v", sent.calls)
		}
		file, err := os.ReadFile(filepath.Join(m.state, "agentbell", "agentbell.log"))
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"ab-7f3k-9q2x-w4m8", "9q2x", "secret-project"} {
			if strings.Contains(string(file), secret) {
				t.Errorf("the log file holds %q:\n%s", secret, file)
			}
		}
	})
}

// timedScripted is a scriptedPlayer that notes when it was asked to play.
type timedScripted struct {
	scriptedPlayer
	at *time.Time
}

func (p timedScripted) Play(ctx context.Context, s alert.Sound) error {
	*p.at = time.Now()
	return p.scriptedPlayer.Play(ctx, s)
}

// SPDX-License-Identifier: MIT

package alert_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
)

func TestDispatchWithoutPlayer(t *testing.T) {
	// The foreground's part of AC-25, with an injected terminal bell; e2e/notify_test.go checks
	// the byte on a real terminal.
	t.Run("SPEC-Alert-001-AC-25 with no usable player the terminal bell stands in, and nothing is started", func(t *testing.T) {
		got := machine{noPlayer: true, bell: true}.run(t, "notify", "--agent", "codex")
		got.silent(t, "with a terminal")
		if got.bells != 1 || len(got.started) != 0 {
			t.Errorf("with a terminal: the bell rang %d times, %d processes started; want one ring and no process", got.bells, len(got.started))
		}
		if wantLog := []string{"level=error cmd=notify agent=codex event=done outcome=bell code=E_NO_PLAYER"}; !slices.Equal(got.log, wantLog) {
			t.Errorf("with a terminal: the log has %q; want %q", got.log, wantLog)
		}

		got = machine{noPlayer: true}.run(t, "notify", "--agent", "codex")
		got.silent(t, "without a terminal")
		if len(got.started) != 0 {
			t.Errorf("without a terminal: %d processes started; want none", len(got.started))
		}
		if wantLog := []string{"level=error cmd=notify agent=codex event=done outcome=silent code=E_NO_PLAYER"}; !slices.Equal(got.log, wantLog) {
			t.Errorf("without a terminal: the log has %q; want %q", got.log, wantLog)
		}

		// With a usable player the bell stays quiet.
		got = machine{bell: true}.run(t, "notify", "--agent", "codex")
		if got.bells != 0 || len(got.started) != 1 {
			t.Errorf("with a player: the bell rang %d times, %d processes started; want no ring and one process", got.bells, len(got.started))
		}
	})
}

func TestDispatchSettings(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-15 an Event that is off, a muted Agent, or nothing to alert with: no Alert at all", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			config  string
			request alert.Request
			want    alert.Outcome
		}{
			{"the Event is off", `{"events": {"waiting": false}}`,
				alert.Request{Agent: "codex", Event: alert.EventWaiting}, alert.OutcomeSkippedEventOff},
			{"another Event is still on", `{"events": {"waiting": false}}`,
				alert.Request{Agent: "codex", Event: alert.EventDone}, alert.OutcomeHandedOff},
			{"done is off", `{"events": {"done": false}}`,
				alert.Request{Agent: "codex", Event: alert.EventDone}, alert.OutcomeSkippedEventOff},
			{"error is off", `{"events": {"error": false}}`,
				alert.Request{Agent: "codex", Event: alert.EventError}, alert.OutcomeSkippedEventOff},
			{"the Agent is muted", `{"agents": {"codex": {"muted": true}}}`,
				alert.Request{Agent: "codex", Event: alert.EventDone}, alert.OutcomeSkippedMuted},
			{"another Agent is not", `{"agents": {"codex": {"muted": true}}}`,
				alert.Request{Agent: "gemini-cli", Event: alert.EventDone}, alert.OutcomeHandedOff},
			{"an Agent with no name is not", `{"agents": {"codex": {"muted": true}}}`,
				alert.Request{Event: alert.EventDone}, alert.OutcomeHandedOff},
			{"the Sound is off, and so are Desktop notifications", `{"sound": {"enabled": false}}`,
				alert.Request{Agent: "gemini-cli", Event: alert.EventDone}, alert.OutcomeSkippedDisabled},
			{"the Sound is off, but Desktop notifications are on", `{"sound": {"enabled": false}, "desktopNotification": {"enabled": true}}`,
				alert.Request{Agent: "gemini-cli", Event: alert.EventDone}, alert.OutcomeHandedOff},
			// The Event is checked first, then the Agent, then what there is to alert with.
			{"off, muted and disabled at once", `{"events": {"done": false}, "agents": {"codex": {"muted": true}}, "sound": {"enabled": false}}`,
				alert.Request{Agent: "codex", Event: alert.EventDone}, alert.OutcomeSkippedEventOff},
			{"muted and disabled at once", `{"agents": {"codex": {"muted": true}}, "sound": {"enabled": false}}`,
				alert.Request{Agent: "codex", Event: alert.EventDone}, alert.OutcomeSkippedMuted},
		} {
			// With a usable player, nothing is started; without one, the bell doesn't ring either.
			for _, m := range []machine{{config: tc.config}, {config: tc.config, noPlayer: true, bell: true}} {
				outcome, got := m.dispatch(t, tc.request)
				if m.noPlayer && tc.want == alert.OutcomeHandedOff {
					continue // an Alert with no player is AC-25's subject
				}
				if outcome != tc.want {
					t.Errorf("%s: Dispatch returned %q; want %q", tc.name, outcome, tc.want)
				}
				wantStarted := 0
				if tc.want == alert.OutcomeHandedOff {
					wantStarted = 1
				}
				if got.bells != 0 || len(got.started) != wantStarted {
					t.Errorf("%s: the bell rang %d times, %d processes started; want no ring and %d processes", tc.name, got.bells, len(got.started), wantStarted)
				}
				wantLog := []string{"level=info cmd=notify agent=" + tc.request.Agent + " event=" + string(tc.request.Event) + " outcome=" + string(tc.want) + " code="}
				if !slices.Equal(got.log, wantLog) {
					t.Errorf("%s: the log has %q; want %q", tc.name, got.log, wantLog)
				}
			}
		}

		// The same through the command a Hook runs.
		got := machine{config: `{"events": {"waiting": false}}`, noPlayer: true, bell: true}.run(t, "notify", "--agent", "codex", "--event", "waiting")
		got.silent(t, "notify for an Event that is off")
		if wantLog := []string{"level=info cmd=notify agent=codex event=waiting outcome=skipped-event-off code="}; got.bells != 0 || len(got.started) != 0 || !slices.Equal(got.log, wantLog) {
			t.Errorf("notify for an Event that is off: %d rings, %d processes, log %q; want none, none and %q", got.bells, len(got.started), got.log, wantLog)
		}
	})
}

func TestDispatchStartFailure(t *testing.T) {
	// A state folder that can't be written, and what the Cooldown has on record after a failed
	// start: cooldown_test.go.
	t.Run("SPEC-Alert-001-AC-14 a background process that can't start is logged as failed", func(t *testing.T) {
		got := machine{startFails: true}.run(t, "notify", "--agent", "codex", "--event", "error")
		got.silent(t, "a failed start")
		wantLog := []string{"level=error cmd=notify agent=codex event=error outcome=failed code=E_PROCESS_START"}
		if !slices.Equal(got.log, wantLog) {
			t.Errorf("the log has %q; want %q", got.log, wantLog)
		}

		// Another command that asks for an Alert is told so.
		outcome, got := machine{startFails: true}.dispatch(t, alert.Request{Agent: "codex", Event: alert.EventError})
		if outcome != alert.OutcomeFailed || !slices.Equal(got.log, wantLog) {
			t.Errorf("Dispatch returned %q, the log has %q; want %q and %q", outcome, got.log, alert.OutcomeFailed, wantLog)
		}
		if outcome, _ := (machine{}).dispatch(t, alert.Request{Agent: "codex", Event: alert.EventDone}); outcome != alert.OutcomeHandedOff {
			t.Errorf("with a start that works, Dispatch returned %q; want %q", outcome, alert.OutcomeHandedOff)
		}
	})

	t.Run("SPEC-Alert-001-AC-14 Dispatch never panics: a programming mistake is logged with its stack trace", func(t *testing.T) {
		outcome, got := machine{broken: true}.dispatch(t, alert.Request{Agent: "codex", Event: alert.EventDone})

		if outcome != alert.OutcomeFailed || got.exit != 0 || len(got.started) != 0 {
			t.Errorf("Dispatch returned %q, exit %d, %d processes started; want %q, 0 and none", outcome, got.exit, len(got.started), alert.OutcomeFailed)
		}
		if len(got.log) != 1 || !strings.HasPrefix(got.log[0], `level=error cmd=notify agent=codex event=done outcome="panic: boom\n`) ||
			!strings.Contains(got.log[0], "dispatch.go") || !strings.HasSuffix(got.log[0], " code=E_INTERNAL") {
			t.Errorf("the log has %.300q; want one record with the panic, its stack trace and code E_INTERNAL", got.log)
		}
	})
}

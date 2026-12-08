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

func TestDispatchStartFailure(t *testing.T) {
	// The Cooldown half of AC-14 (a state folder that can't be written) comes with T-06.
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

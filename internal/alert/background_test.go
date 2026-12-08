// SPDX-License-Identifier: MIT

package alert_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/alert/sound"
	"github.com/astro05/AgentBell/internal/platform"
)

// scriptedPlayer is a player that ends as told, and notes that it was asked.
type scriptedPlayer struct {
	name  string
	err   error
	asked *[]string // the names of the players asked, in order, with the Sound each got
}

func (p scriptedPlayer) Name() string { return p.name }

func (p scriptedPlayer) Play(_ context.Context, s alert.Sound) error {
	*p.asked = append(*p.asked, p.name+" "+s.Name)
	return p.err
}

// hangingPlayer is a player that never ends by itself: it runs until its context does, as a
// program that platform.RunBounded has to kill.
type hangingPlayer struct {
	until *time.Time // the deadline it was given
}

func (hangingPlayer) Name() string { return "hanging" }

func (p hangingPlayer) Play(ctx context.Context, _ alert.Sound) error {
	*p.until, _ = ctx.Deadline()
	<-ctx.Done()
	return &platform.Error{Code: platform.CodeDeadline, Err: context.Cause(ctx)}
}

func TestBackgroundAlertEnds(t *testing.T) {
	// e2e/notify_test.go runs the binary against hanging programs on Linux and macOS, where the
	// player's own cap (the Sound's length + 2 s) ends them. This is the deadline of _alert
	// itself, on every OS, shortened so the test needn't wait for it. The hanging notifier and
	// the 30 s Sound of this AC come with T-05 and T-04.
	t.Run("SPEC-Alert-001-AC-24 _alert ends at its deadline when its player hangs", func(t *testing.T) {
		if alert.AlertDeadline != 5*time.Second {
			t.Errorf("the background alert process may run for %v; want 5 s (INV-03)", alert.AlertDeadline)
		}
		const deadline = 200 * time.Millisecond // far below the 3.2 s the player's own cap allows
		var until time.Time
		started := time.Now()

		got := machine{players: []alert.Player{hangingPlayer{&until}}, deadline: deadline}.run(t, "_alert", "--agent", "codex", "--event", "done")

		got.silent(t, "_alert")
		if took := time.Since(started); took > 2*time.Second {
			t.Errorf("_alert took %v; want it to end at its deadline of %v", took, deadline)
		}
		if until.IsZero() || until.After(time.Now()) {
			t.Errorf("the player was given until %v after the start; want the deadline of _alert, %v", until.Sub(started), deadline)
		}
		if want := []string{"level=error cmd=alert agent=codex event=done outcome=sound-failed code=E_DEADLINE"}; !slices.Equal(got.log, want) {
			t.Errorf("the log has %q; want %q", got.log, want)
		}
	})
}

func TestBackgroundAlertArguments(t *testing.T) {
	// notify starts _alert with an Agent ID (or none) and an Event. A person can run it with
	// anything, and what the log's agent and event fields hold must not be free text (INV-05).
	t.Run("SPEC-Alert-001-AC-41 _alert refuses an Agent or Event that notify would not send", func(t *testing.T) {
		for _, args := range [][]string{
			{"_alert", "--agent", "SECRET-PAYLOAD-123 in the log", "--event", "done"},
			{"_alert", "--agent", "codex", "--event", "SECRET-PAYLOAD-123"},
			{"_alert", "--agent", "codex"},
		} {
			var asked []string

			got := machine{players: []alert.Player{scriptedPlayer{"pw-play", nil, &asked}}}.run(t, args...)

			got.silent(t, strings.Join(args, " "))
			if len(asked) != 0 {
				t.Errorf("%q: a Sound was played (%q); want none", args, asked)
			}
			if want := []string{"level=warn cmd=alert agent= event= outcome=error code=E_USAGE"}; !slices.Equal(got.log, want) {
				t.Errorf("%q: the log has %q; want %q", args, got.log, want)
			}
		}

		// No Agent is what notify sends for a Hook that names none.
		var asked []string
		got := machine{players: []alert.Player{scriptedPlayer{"pw-play", nil, &asked}}}.run(t, "_alert", "--agent", "", "--event", "waiting")
		if want := []string{"level=info cmd=alert agent= event=waiting outcome=sound-played:pw-play code="}; !slices.Equal(got.log, want) || len(asked) != 1 {
			t.Errorf("no Agent: the log has %q, %d Sounds played; want %q and one", got.log, len(asked), want)
		}
	})
}

// The sound package's tests check what the players do (their part of these ACs). These check the
// other half: the background process logs what came of it, unchanged.
func TestBackgroundAlertLog(t *testing.T) {
	failed := errors.New("exit status 1")
	for _, tc := range []struct {
		name    string
		players func(asked *[]string) []alert.Player
		asked   []string
		log     string
	}{
		{
			name: "SPEC-Alert-001-AC-22 a Sound played by the second player is logged as played with it",
			players: func(asked *[]string) []alert.Player {
				return []alert.Player{scriptedPlayer{"pw-play", failed, asked}, scriptedPlayer{"paplay", nil, asked}, scriptedPlayer{"aplay", nil, asked}}
			},
			asked: []string{"pw-play chime", "paplay chime"},
			log:   "level=info cmd=alert agent=codex event=done outcome=sound-played:paplay code=",
		},
		{
			name: "SPEC-Alert-001-AC-22 a Sound no player could play is logged with E_SOUND_FAILED",
			players: func(asked *[]string) []alert.Player {
				return []alert.Player{scriptedPlayer{"pw-play", failed, asked}, scriptedPlayer{"paplay", failed, asked}, scriptedPlayer{"aplay", failed, asked}}
			},
			asked: []string{"pw-play chime", "paplay chime", "aplay chime"},
			log:   "level=error cmd=alert agent=codex event=done outcome=sound-failed code=E_SOUND_FAILED",
		},
		{
			name: "SPEC-Alert-001-AC-23 a player killed at its deadline is logged with E_DEADLINE",
			players: func(asked *[]string) []alert.Player {
				overran := &platform.Error{Code: platform.CodeDeadline, Err: context.DeadlineExceeded}
				return []alert.Player{scriptedPlayer{"pw-play", overran, asked}, scriptedPlayer{"paplay", nil, asked}}
			},
			asked: []string{"pw-play chime"},
			log:   "level=error cmd=alert agent=codex event=done outcome=sound-failed code=E_DEADLINE",
		},
		{
			name: "SPEC-Alert-001-AC-26 the Windows beep is logged as sound-beep",
			players: func(asked *[]string) []alert.Player {
				return []alert.Player{scriptedPlayer{"PlaySound", fmt.Errorf("no audio device: %w", sound.ErrBeep), asked}}
			},
			asked: []string{"PlaySound chime"},
			log:   "level=error cmd=alert agent=codex event=done outcome=sound-beep code=E_SOUND_FAILED",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var asked []string

			got := machine{players: tc.players(&asked)}.run(t, "_alert", "--agent", "codex", "--event", "done")

			got.silent(t, "_alert")
			if !slices.Equal(asked, tc.asked) {
				t.Errorf("the players were asked as %q; want %q", asked, tc.asked)
			}
			if !slices.Equal(got.log, []string{tc.log}) {
				t.Errorf("the log has %q; want one record, %q", got.log, tc.log)
			}
		})
	}
}

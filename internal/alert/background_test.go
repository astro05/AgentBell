// SPDX-License-Identifier: MIT

package alert_test

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

// timedPlayer is a player that notes how long it was given, and plays nothing.
type timedPlayer struct {
	until *time.Time // the deadline it was given
}

func (timedPlayer) Name() string { return "timed" }

func (p timedPlayer) Play(ctx context.Context, _ alert.Sound) error {
	*p.until, _ = ctx.Deadline()
	return nil
}

func TestBackgroundAlertEnds(t *testing.T) {
	// e2e/notify_test.go runs the binary against hanging programs on Linux and macOS, where the
	// player's own cap (the Sound's length + 2 s) ends them. This is the deadline of _alert
	// itself, on every OS, shortened so the test needn't wait for it. The hanging notifier of
	// this AC comes with T-05.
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

	t.Run("SPEC-Alert-001-AC-24 a 30 s Sound is given until _alert's deadline, not its own length", func(t *testing.T) {
		long := wavFile(t, 30*time.Second)
		var until time.Time
		started := time.Now()

		got := machine{players: []alert.Player{timedPlayer{&until}}, config: soundConfig(t, map[string]any{"default": long})}.run(t, "_alert", "--agent", "codex", "--event", "done")

		got.silent(t, "_alert")
		if given := until.Sub(started); given < 4*time.Second || given > 6*time.Second {
			t.Errorf("the player was given %v for a 30 s Sound; want _alert's deadline of 5 s", given)
		}
		if want := []string{"level=info cmd=alert agent=codex event=done outcome=sound-played:timed code="}; !slices.Equal(got.log, want) {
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

// wavFile writes a WAV file of silence, length long, and returns its path.
func wavFile(t *testing.T, length time.Duration) string {
	t.Helper()
	const rate = 8000 // 8-bit mono: one byte a sample
	le := binary.LittleEndian
	data := make([]byte, int(length.Seconds()*rate))
	file := append([]byte("RIFF"), le.AppendUint32(nil, uint32(36+len(data)))...)
	file = append(file, "WAVEfmt "...)
	file = le.AppendUint32(file, 16)
	file = le.AppendUint16(file, 1) // PCM
	file = le.AppendUint16(file, 1) // mono
	file = le.AppendUint32(file, rate)
	file = le.AppendUint32(file, rate) // bytes a second
	file = le.AppendUint16(file, 1)    // bytes a frame
	file = le.AppendUint16(file, 8)    // bits a sample
	file = append(file, "data"...)
	file = le.AppendUint32(file, uint32(len(data)))
	file = append(file, data...)
	path := filepath.Join(t.TempDir(), "my sound.wav")
	if err := os.WriteFile(path, file, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// soundConfig is a config file with these values under "sound".
func soundConfig(t *testing.T, settings map[string]any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"sound": settings})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The sound package's test checks which Sound a SoundRef names. This checks the other half: the
// background process plays the Sound of its Event, and logs a file it couldn't use.
func TestBackgroundAlertSound(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-18 _alert plays the Event's own Sound, else the default one chosen, else the Event default Sound, which also stands in for a file it can't use", func(t *testing.T) {
		wav := wavFile(t, 300*time.Millisecond)
		missing := filepath.Join(t.TempDir(), "missing.wav")
		mp3 := filepath.Join(t.TempDir(), "song.wav")
		if err := os.WriteFile(mp3, []byte("ID3\x04\x00\x00\x00\x00\x00\x00\xff\xfb\x90\x00 not a WAV"), 0o644); err != nil {
			t.Fatal(err)
		}
		huge := wavFile(t, 300*time.Millisecond)
		if err := os.Truncate(huge, 50<<20); err != nil {
			t.Fatal(err)
		}
		failed := errors.New("exit status 1")

		for _, tc := range []struct {
			name   string
			config map[string]any // nil: no config file
			event  string
			fails  bool // the player fails
			asked  []string
			log    []string
		}{
			{"the Event's own file", map[string]any{"default": "bell", "done": wav}, "done", false,
				[]string{"pw-play " + wav},
				[]string{"level=info cmd=alert agent=codex event=done outcome=sound-played:pw-play code="}},
			{"no Sound of its own: the default", map[string]any{"default": "bell", "done": wav}, "waiting", false,
				[]string{"pw-play bell"},
				[]string{"level=info cmd=alert agent=codex event=waiting outcome=sound-played:pw-play code="}},
			{"the Event's own built-in", map[string]any{"default": wav, "waiting": "bell"}, "waiting", false,
				[]string{"pw-play bell"},
				[]string{"level=info cmd=alert agent=codex event=waiting outcome=sound-played:pw-play code="}},
			{"a missing file", map[string]any{"default": "bell", "error": missing}, "error", false,
				[]string{"pw-play chime"},
				[]string{"level=warn cmd=alert agent=codex event=error outcome=sound-played:pw-play code=E_SOUND_FILE"}},
			{"an MP3", map[string]any{"default": "bell", "error": mp3}, "error", false,
				[]string{"pw-play chime"},
				[]string{"level=warn cmd=alert agent=codex event=error outcome=sound-played:pw-play code=E_SOUND_FILE"}},
			{"a 50 MiB WAV", map[string]any{"default": "bell", "error": huge}, "error", false,
				[]string{"pw-play chime"},
				[]string{"level=warn cmd=alert agent=codex event=error outcome=sound-played:pw-play code=E_SOUND_FILE"}},
			// What became of playing says more than the file that wasn't used.
			{"a missing file, and chime doesn't play either", map[string]any{"error": missing}, "error", true,
				[]string{"pw-play chime"},
				[]string{"level=error cmd=alert agent=codex event=error outcome=sound-failed code=E_SOUND_FAILED"}},
			// Nothing chosen: each Event plays its Event default Sound (REQ-Alert-002).
			{"no Sound chosen: done", nil, "done", false,
				[]string{"pw-play chime"},
				[]string{"level=info cmd=alert agent=codex event=done outcome=sound-played:pw-play code="}},
			{"no Sound chosen: waiting", nil, "waiting", false,
				[]string{"pw-play bell"},
				[]string{"level=info cmd=alert agent=codex event=waiting outcome=sound-played:pw-play code="}},
			{"no Sound chosen: error", nil, "error", false,
				[]string{"pw-play chime"},
				[]string{"level=info cmd=alert agent=codex event=error outcome=sound-played:pw-play code="}},
			{"a default Sound chosen: done plays it", map[string]any{"default": "chime"}, "done", false,
				[]string{"pw-play chime"},
				[]string{"level=info cmd=alert agent=codex event=done outcome=sound-played:pw-play code="}},
			{"a default Sound chosen: waiting plays it", map[string]any{"default": "chime"}, "waiting", false,
				[]string{"pw-play chime"},
				[]string{"level=info cmd=alert agent=codex event=waiting outcome=sound-played:pw-play code="}},
			{"a default Sound chosen: error plays it", map[string]any{"default": "chime"}, "error", false,
				[]string{"pw-play chime"},
				[]string{"level=info cmd=alert agent=codex event=error outcome=sound-played:pw-play code="}},
			{"waiting's own file is missing: its Event default Sound", map[string]any{"waiting": missing}, "waiting", false,
				[]string{"pw-play bell"},
				[]string{"level=warn cmd=alert agent=codex event=waiting outcome=sound-played:pw-play code=E_SOUND_FILE"}},
			{"the default Sound's file can't be used: waiting plays its Event default Sound", map[string]any{"default": mp3}, "waiting", false,
				[]string{"pw-play bell"},
				[]string{"level=warn cmd=alert agent=codex event=waiting outcome=sound-played:pw-play code=E_SOUND_FILE"}},
			// Started by hand, or for a Desktop notification alone.
			{"the Sound is off", map[string]any{"enabled": false, "done": wav}, "done", false, nil, nil},
		} {
			var asked []string
			player := scriptedPlayer{"pw-play", nil, &asked}
			if tc.fails {
				player.err = failed
			}

			config := ""
			if tc.config != nil {
				config = soundConfig(t, tc.config)
			}
			got := machine{players: []alert.Player{player}, config: config}.run(t, "_alert", "--agent", "codex", "--event", tc.event)

			got.silent(t, tc.name)
			if !slices.Equal(asked, tc.asked) {
				t.Errorf("%s: the player was asked as %q; want %q", tc.name, asked, tc.asked)
			}
			if !slices.Equal(got.log, tc.log) {
				t.Errorf("%s: the log has %q; want %q", tc.name, got.log, tc.log)
			}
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

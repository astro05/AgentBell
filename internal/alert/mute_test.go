// SPDX-License-Identifier: MIT

package alert_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/alert/desktop"
	"github.com/astro05/AgentBell/internal/platform"
)

func TestMute(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-58 a Mute of everything or of a place skips the Alert before the Cooldown", func(t *testing.T) {
		start := time.Now().Truncate(time.Second)
		p, q := filepath.Join(t.TempDir(), "api"), filepath.Join(t.TempDir(), "web")
		type setup func(dirs platform.Dirs) error
		cases := []struct {
			name         string
			mute         setup
			wantP, wantQ alert.Outcome
		}{
			{"everything", func(d platform.Dirs) error { return alert.SetMute(d, "", "", start.Add(time.Hour)) },
				alert.OutcomeSkippedMuted, alert.OutcomeSkippedMuted},
			{"place P", func(d platform.Dirs) error {
				return alert.SetMute(d, desktop.Place(p), desktop.Project(p), start.Add(time.Hour))
			}, alert.OutcomeSkippedMuted, alert.OutcomeHandedOff},
			{"ended a minute ago", func(d platform.Dirs) error { return alert.SetMute(d, "", "", start.Add(-time.Minute)) },
				alert.OutcomeHandedOff, alert.OutcomeHandedOff},
			{"not JSON", func(d platform.Dirs) error {
				if err := os.MkdirAll(d.State, 0o700); err != nil {
					return err
				}
				return os.WriteFile(filepath.Join(d.State, "mute.json"), []byte("{broken"), 0o600)
			}, alert.OutcomeHandedOff, alert.OutcomeHandedOff},
		}
		for _, c := range cases {
			state := t.TempDir()
			dirs := platform.Dirs{State: filepath.Join(state, "agentbell")}
			if err := c.mute(dirs); err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			clock := &clockAt{start}
			m := machine{state: state, now: clock.now, config: `{"cooldownSeconds": 3}`}
			gotP, _ := m.dispatch(t, alert.Request{Agent: "a", Session: "p", Event: alert.EventDone, Folder: p})
			gotQ, _ := m.dispatch(t, alert.Request{Agent: "a", Session: "q", Event: alert.EventDone, Folder: q})
			if gotP != c.wantP || gotQ != c.wantQ {
				t.Errorf("%s: P %s, Q %s; want %s, %s", c.name, gotP, gotQ, c.wantP, c.wantQ)
			}
			if c.name != "everything" {
				continue
			}
			if err := alert.ClearMute(dirs, ""); err != nil {
				t.Fatal(err)
			}
			clock.t = start.Add(time.Second)
			if got, _ := m.dispatch(t, alert.Request{Agent: "a", Session: "p", Event: alert.EventDone, Folder: p}); got != alert.OutcomeHandedOff {
				t.Errorf("after ClearMute, 1 s after a muted call: %s; want handed-off (a muted call holds no Cooldown)", got)
			}
		}
	})

	t.Run("SPEC-Alert-001-AC-58 ReadMute drops what ended, and MuteEnd ends tomorrow at 08:00", func(t *testing.T) {
		dirs := platform.Dirs{State: t.TempDir()}
		now := time.Now().Truncate(time.Second)
		if err := alert.SetMute(dirs, "3fa9c2e1", "api", now.Add(-time.Minute)); err != nil {
			t.Fatal(err)
		}
		if err := alert.SetMute(dirs, "0badc0de", "web", now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		m := alert.ReadMute(dirs, now)
		if len(m.Projects) != 1 || m.Projects[0].Project != "web" || !m.Until.IsZero() {
			t.Errorf("ReadMute = %+v; want only web (EC-46)", m)
		}
		if !m.Muted("0badc0de", now) || m.Muted("3fa9c2e1", now) || m.Muted("", now) {
			t.Errorf("Muted: web %v, api %v, no place %v", m.Muted("0badc0de", now), m.Muted("3fa9c2e1", now), m.Muted("", now))
		}
		if err := alert.ClearMute(dirs, "0badc0de"); err != nil {
			t.Fatal(err)
		}
		if m := alert.ReadMute(dirs, now); len(m.Projects) != 0 {
			t.Errorf("after ClearMute of web: %+v", m)
		}
		info, err := os.Stat(filepath.Join(dirs.State, "mute.json"))
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("mute.json mode %v; want 0600", info.Mode().Perm())
		}

		berlin := time.FixedZone("CET", 3600)
		evening := time.Date(2026, 3, 28, 22, 0, 0, 0, berlin) // the evening before a DST change (EC-48)
		if got, want := alert.MuteEnd(alert.MuteTomorrow, evening), time.Date(2026, 3, 29, 8, 0, 0, 0, berlin); !got.Equal(want) {
			t.Errorf("MuteEnd(tomorrow) = %v; want %v", got, want)
		}
		late := time.Date(2026, 12, 18, 23, 30, 0, 0, time.UTC)
		end := alert.MuteEnd(alert.Mute1h, late)
		if got := alert.ClockTime(end, late); got != "tomorrow 00:30" {
			t.Errorf("1h at 23:30 shows %q; want tomorrow 00:30 (EC-49)", got)
		}
		if got := alert.ClockTime(alert.MuteEnd(alert.Mute30m, late.Add(-2*time.Hour)), late.Add(-2*time.Hour)); got != "22:00" {
			t.Errorf("30m at 21:30 shows %q; want 22:00", got)
		}
	})
}

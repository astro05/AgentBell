// SPDX-License-Identifier: MIT

package alert_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/doctor"
	"github.com/astro05/AgentBell/internal/platform"
)

// checkDoctor runs `agentbell doctor --json` on m and returns the items of its Alert section.
func (m machine) checkDoctor(t *testing.T) []doctor.Item {
	t.Helper()
	got := m.exec(t, func(a *alert.Alerter) cli.Command { return cli.Doctor(a.DoctorSection) }, "doctor", "--json")
	if got.exit != 0 {
		t.Fatalf("doctor: exit %d, stderr %q", got.exit, got.stderr)
	}
	var doc struct {
		Sections []struct {
			Title string        `json:"title"`
			Items []doctor.Item `json:"items"`
		} `json:"sections"`
	}
	if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil {
		t.Fatalf("doctor --json: %v\n%s", err, got.stdout)
	}
	for _, s := range doc.Sections {
		if s.Title == "Alert" {
			return s.Items
		}
	}
	t.Fatalf("doctor has no Alert section:\n%s", got.stdout)
	return nil
}

// find returns the item labelled label; ok is false when there is none.
func find(items []doctor.Item, label string) (doctor.Item, bool) {
	for _, it := range items {
		if it.Label == label {
			return it, true
		}
	}
	return doctor.Item{}, false
}

func TestDoctorSection(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-39 the Alert section of each kind of machine", func(t *testing.T) {
		const powershell = "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"
		missing := filepath.Join(t.TempDir(), "gone.wav")
		config, _ := json.Marshal(map[string]any{"sound": map[string]any{"error": missing}, "cooldownSeconds": 7})
		for _, c := range []struct {
			name     string
			m        machine
			check    func(items []doctor.Item) string // "" when the items are right
			problems int
		}{
			{
				name: "Linux with no usable player",
				m:    machine{host: &alert.Host{GOOS: "linux"}, noPlayer: true},
				check: func(items []doctor.Item) string {
					it, ok := find(items, "Players")
					if !ok || it.Status != doctor.StatusProblem || !strings.Contains(it.Hint, "pw-play (PipeWire), paplay (PulseAudio), aplay (ALSA)") {
						return "no problem item naming the three players with the install hint"
					}
					for _, p := range []string{"pw-play", "paplay", "aplay"} {
						if it, ok := find(items, "Player "+p); !ok || it.Value != "not usable here" {
							return "player " + p + " is not listed as not usable"
						}
					}
					return ""
				},
				problems: 1,
			},
			{
				name: "macOS",
				m:    machine{host: &alert.Host{GOOS: "darwin"}, players: []alert.Player{scriptedPlayer{name: "afplay"}}},
				check: func(items []doctor.Item) string {
					it, ok := find(items, "Script Editor")
					if !ok || it.Status != doctor.StatusInfo || !strings.Contains(it.Hint, "allow Script Editor in System Settings › Notifications") {
						return "no info item about allowing Script Editor"
					}
					if it, ok := find(items, "Player afplay"); !ok || it.Status != doctor.StatusOK {
						return "afplay is not shown as usable"
					}
					return ""
				},
			},
			{
				name: "Windows",
				m: machine{host: &alert.Host{GOOS: "windows", AppID: "not registered"}, players: []alert.Player{scriptedPlayer{name: "PlaySound"}},
					notifiers: []alert.Notifier{scriptedNotifier{name: "toast"}}},
				check: func(items []doctor.Item) string {
					if it, ok := find(items, "Player PlaySound"); !ok || it.Status != doctor.StatusOK {
						return "PlaySound is not ok"
					}
					if it, ok := find(items, "Toast app ID"); !ok || !strings.HasPrefix(it.Value, "not registered") {
						return "the toast app ID's state is not shown"
					}
					if it, ok := find(items, "Notifier toast"); !ok || it.Status != doctor.StatusOK {
						return "the toast notifier is not ok"
					}
					return ""
				},
			},
			{
				name: "WSL",
				m: machine{host: &alert.Host{GOOS: "linux", WSL: true, PowerShell: powershell}, players: []alert.Player{scriptedPlayer{name: "powershell.exe"}},
					notifiers: []alert.Notifier{scriptedNotifier{name: "powershell.exe"}}},
				check: func(items []doctor.Item) string {
					if it, ok := find(items, "Windows host"); !ok || it.Value != powershell || it.Status != doctor.StatusOK {
						return "the Windows host's path is not shown"
					}
					if it, ok := find(items, "Player paplay"); !ok || it.Value != "not usable here" {
						return "paplay is not listed"
					}
					return ""
				},
			},
		} {
			c.m.config = string(config)
			items := c.m.checkDoctor(t)
			if why := c.check(items); why != "" {
				t.Errorf("%s: %s; items:\n%+v", c.name, why, items)
			}
			// What every machine shows.
			if it, ok := find(items, "Event error"); !ok || it.Status != doctor.StatusWarn || !strings.Contains(it.Value, missing) || !strings.Contains(it.Value, "E_SOUND_FILE") {
				t.Errorf("%s: the missing Sound file is %+v; want a warn item naming it with E_SOUND_FILE", c.name, it)
			}
			if it, ok := find(items, "Desktop notification"); !ok || it.Value != "off" {
				t.Errorf("%s: Desktop notification is %+v; want off", c.name, it)
			}
			if it, ok := find(items, "Cooldown"); !ok || it.Value != "7 s" {
				t.Errorf("%s: Cooldown is %+v; want 7 s", c.name, it)
			}
			problems := 0
			for _, it := range items {
				if it.Status == doctor.StatusProblem {
					problems++
				}
			}
			if problems != c.problems {
				t.Errorf("%s: %d problem items; want %d:\n%+v", c.name, problems, c.problems, items)
			}
		}
	})
}

func TestDoctorEventSounds(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-18 doctor shows the Sound each Event plays: its Event default Sound, else the user's", func(t *testing.T) {
		for _, c := range []struct {
			config string
			want   map[string]string // label → value
		}{
			{"", map[string]string{"Event done": "on, Sound chime (built-in)", "Event waiting": "on, Sound bell (built-in)", "Event error": "on, Sound chime (built-in)"}},
			{`{"sound": {"default": "chime"}}`, map[string]string{"Event done": "on, Sound chime (built-in)", "Event waiting": "on, Sound chime (built-in)", "Event error": "on, Sound chime (built-in)"}},
			{`{"sound": {"default": "chime", "waiting": "bell"}}`, map[string]string{"Event done": "on, Sound chime (built-in)", "Event waiting": "on, Sound bell (built-in)"}},
		} {
			items := machine{config: c.config, players: []alert.Player{scriptedPlayer{name: "pw-play"}}}.checkDoctor(t)
			for label, want := range c.want {
				if it, ok := find(items, label); !ok || it.Value != want {
					t.Errorf("config %q: %s is %+v; want the value %q", c.config, label, it, want)
				}
			}
		}

		// A file waiting can't play: its hint names the Sound that plays instead, its Event default.
		missing, _ := json.Marshal(map[string]any{"sound": map[string]any{"waiting": filepath.Join(t.TempDir(), "gone.wav")}})
		items := machine{config: string(missing), players: []alert.Player{scriptedPlayer{name: "pw-play"}}}.checkDoctor(t)
		if it, ok := find(items, "Event waiting"); !ok || it.Status != doctor.StatusWarn || !strings.HasPrefix(it.Hint, "bell plays instead; ") {
			t.Errorf("waiting with a missing file: %+v; want a warning whose hint starts \"bell plays instead; \"", it)
		}
	})
}

func TestDoctorTrayItems(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-64 the doctor shows the Mute, whether Sessions can be written and the URL scheme", func(t *testing.T) {
		state := t.TempDir()
		dirs := platform.ResolveDirs(runtime.GOOS, func(name string) string {
			switch name {
			case "XDG_STATE_HOME", "XDG_CACHE_HOME", "LOCALAPPDATA":
				return state
			}
			return ""
		}, t.TempDir())
		now := time.Date(2026, 12, 18, 13, 0, 0, 0, time.Local)
		if err := alert.SetMute(dirs, "", "", time.Date(2026, 12, 18, 14, 30, 0, 0, time.Local)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dirs.State, "sessions"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		m := machine{state: state, now: func() time.Time { return now }, host: &alert.Host{GOOS: "windows", AppID: "registered", Scheme: "registered"}}
		items := m.checkDoctor(t)
		if it, ok := find(items, "Mute"); !ok || it.Value != "muted until 14:30" || it.Status != doctor.StatusInfo {
			t.Errorf("Mute is %+v; want info muted until 14:30", it)
		}
		if it, ok := find(items, "Sessions"); !ok || it.Status != doctor.StatusWarn || !strings.Contains(it.Value, "can't be written") {
			t.Errorf("Sessions is %+v; want a warn item: can't be written", it)
		}
		if it, ok := find(items, "URL scheme"); !ok || it.Status != doctor.StatusInfo || !strings.HasPrefix(it.Value, "agentbell: registered") {
			t.Errorf("URL scheme is %+v; want info agentbell: registered", it)
		}
	})
}

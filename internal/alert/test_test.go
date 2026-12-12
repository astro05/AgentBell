// SPDX-License-Identifier: MIT

package alert_test

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
)

// e2e/test_cmd_test.go runs the binary against fake programs on Linux and macOS. These are the
// same rules with fake players and notifiers, on every OS.

const (
	chimeAndBell = "Sound \"chime\"  played with pw-play\nSound \"bell\"  played with pw-play\n"
	offHint      = "Desktop notifications are off. Turn them on with: agentbell config set desktopNotification.enabled true\n"
)

func TestTestNotification(t *testing.T) {
	sample := alert.Notification{Title: "AgentBell: test", Body: "If you can read this, desktop notifications work."}

	t.Run("SPEC-Alert-001-AC-37 agentbell test shows a sample Desktop notification, also when they are off", func(t *testing.T) {
		// The sample names the Origin of the folder test runs in: here <tmp>/proj, no terminal.
		proj := filepath.Join(t.TempDir(), "proj")
		sample := alert.Notification{Title: "AgentBell \u00b7 proj: test", Body: sample.Body}
		for _, tc := range []struct {
			name, config, want string
		}{
			{"notifications off", "", chimeAndBell + "Desktop notification  shown with D-Bus\n" + offHint},
			{"notifications on", notificationsOn, chimeAndBell + "Desktop notification  shown with D-Bus\n"},
		} {
			var played []string
			var shown []alert.Notification
			m := machine{
				config:    tc.config,
				players:   []alert.Player{scriptedPlayer{"pw-play", nil, &played}},
				notifiers: []alert.Notifier{scriptedNotifier{"D-Bus", nil, &shown}},
				getwd:     func() (string, error) { return proj, nil },
			}

			got := m.run(t, "test")

			if got.exit != 0 || got.stdout != tc.want || got.stderr != "" {
				t.Errorf("%s: exit %d, stdout %q, stderr %q; want exit 0, stdout %q and no stderr", tc.name, got.exit, got.stdout, got.stderr, tc.want)
			}
			if want := []alert.Notification{sample}; !slices.Equal(shown, want) {
				t.Errorf("%s: the notifier was asked to show %+v; want %+v", tc.name, shown, want)
			}
			if len(played) != 2 {
				t.Errorf("%s: the player ran %d times; want once per Sound", tc.name, len(played))
			}
		}
	})

	t.Run("SPEC-Alert-001-AC-38 a notification that can't be shown is a failed step", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			notifiers func(shown *[]alert.Notification) []alert.Notifier
			line      string
		}{
			{"every notifier fails",
				func(shown *[]alert.Notification) []alert.Notifier {
					return []alert.Notifier{scriptedNotifier{"D-Bus", errors.New("no"), shown}, scriptedNotifier{"notify-send", errors.New("no"), shown}}
				},
				"Desktop notification  not shown: every notifier failed (E_NOTIFIER)\n"},
			{"no usable notifier",
				func(*[]alert.Notification) []alert.Notifier { return nil },
				"Desktop notification  not shown: no usable notifier (E_NOTIFIER)\n"},
		} {
			var played []string
			var shown []alert.Notification
			m := machine{
				config:    notificationsOn,
				players:   []alert.Player{scriptedPlayer{"pw-play", nil, &played}},
				notifiers: tc.notifiers(&shown),
			}

			got := m.run(t, "test")

			wantErr := "agentbell: 1 of 3 test steps failed (E_TEST_FAILED)\n"
			if got.exit != 3 || got.stdout != chimeAndBell+tc.line || got.stderr != wantErr {
				t.Errorf("%s: exit %d, stdout %q, stderr %q; want exit 3, stdout %q, stderr %q", tc.name, got.exit, got.stdout, got.stderr, chimeAndBell+tc.line, wantErr)
			}

			// The same as JSON: one entry per step.
			got = m.run(t, "test", "--json")
			var report struct {
				SchemaVersion int
				Steps         []struct{ Step, Sound, Result, Method, Code string }
				Failed        int
			}
			if err := json.Unmarshal([]byte(got.stdout), &report); err != nil {
				t.Fatalf("%s: --json printed %q: %v", tc.name, got.stdout, err)
			}
			if got.exit != 3 || report.SchemaVersion != 1 || report.Failed != 1 || len(report.Steps) != 3 {
				t.Fatalf("%s: --json: exit %d, report %+v; want exit 3, schemaVersion 1, three steps and one failed", tc.name, got.exit, report)
			}
			if last := report.Steps[2]; last.Step != "notification" || last.Sound != "" || last.Result != "failed" || last.Method != "" || last.Code != "E_NOTIFIER" {
				t.Errorf("%s: --json: the last step is %+v; want a failed notification with E_NOTIFIER", tc.name, last)
			}
		}

		// Everything fails: exit 1.
		var played []string
		var shown []alert.Notification
		m := machine{
			players:   []alert.Player{scriptedPlayer{"pw-play", errors.New("no"), &played}},
			notifiers: []alert.Notifier{scriptedNotifier{"D-Bus", errors.New("no"), &shown}},
		}
		if got := m.run(t, "test"); got.exit != 1 || got.stderr != "agentbell: 3 of 3 test steps failed (E_TEST_FAILED)\n" {
			t.Errorf("everything fails: exit %d, stderr %q; want exit 1 and 3 of 3 steps failed", got.exit, got.stderr)
		}
	})

	t.Run("SPEC-Alert-001-AC-38 --no-sound and --no-notification each leave out one kind of step, and both together is a mistake", func(t *testing.T) {
		var played []string
		var shown []alert.Notification
		m := machine{
			players:   []alert.Player{scriptedPlayer{"pw-play", nil, &played}},
			notifiers: []alert.Notifier{scriptedNotifier{"D-Bus", nil, &shown}},
		}

		got := m.run(t, "test", "--no-sound")
		if want := "Desktop notification  shown with D-Bus\n" + offHint; got.exit != 0 || got.stdout != want || len(played) != 0 || len(shown) != 1 {
			t.Errorf("--no-sound: exit %d, stdout %q, %d Sounds, %d notifications; want exit 0, %q, none and one", got.exit, got.stdout, len(played), len(shown), want)
		}

		got = m.run(t, "test", "--no-sound", "--json")
		if want := `{"schemaVersion":1,"steps":[{"step":"notification","sound":"","result":"shown","method":"D-Bus","code":""}],"failed":0}` + "\n"; got.exit != 0 || got.stdout != want {
			t.Errorf("--no-sound --json: exit %d, stdout %q; want exit 0 and %q", got.exit, got.stdout, want)
		}

		played, shown = nil, nil
		got = m.run(t, "test", "--no-notification")
		if got.exit != 0 || got.stdout != chimeAndBell || len(played) != 2 || len(shown) != 0 {
			t.Errorf("--no-notification: exit %d, stdout %q, %d Sounds, %d notifications; want exit 0, %q, two and none", got.exit, got.stdout, len(played), len(shown), chimeAndBell)
		}

		played, shown = nil, nil
		got = m.run(t, "test", "--no-sound", "--no-notification")
		if got.exit != 2 || got.stdout != "" || !strings.Contains(got.stderr, "(E_USAGE)") || len(played) != 0 || len(shown) != 0 {
			t.Errorf("both: exit %d, stdout %q, stderr %q, %d Sounds, %d notifications; want exit 2 with E_USAGE and nothing done", got.exit, got.stdout, got.stderr, len(played), len(shown))
		}
	})
}

// SPDX-License-Identifier: MIT

package alert_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/alert/sound"
	"github.com/astro05/AgentBell/internal/config"
)

// e2e/test_cmd_test.go runs the binary against fake programs on Linux and macOS. These are the
// same rules with fake players and notifiers, on every OS.

const offHint = "ℹ Desktop notifications are off. Turn them on with: agentbell config set desktopNotification.enabled true\n"

// The rows of `test`'s table (D17): step, result, with.
var (
	chimeRow = [3]string{`Sound "chime"`, "✓ played", "pw-play"}
	bellRow  = [3]string{`Sound "bell"`, "✓ played", "pw-play"}
	shownRow = [3]string{"Desktop notification", "✓ shown", "D-Bus"}
	failRow  = [3]string{"Desktop notification", "✗ not shown", "—"}
)

// testTable is `test`'s table without colour (SPEC-Alert-001 D17): the head Step, Result, With;
// Step as wide as its longest label, Result 12 wide and With 14.
func testTable(rows ...[3]string) string {
	width := len("Step")
	for _, r := range rows {
		width = max(width, utf8.RuneCountInString(r[0]))
	}
	border := func(left, cross, right string) string {
		return left + strings.Repeat("─", width+2) + cross + strings.Repeat("─", 14) + cross + strings.Repeat("─", 16) + right + "\n"
	}
	cell := func(text string, w int) string {
		return " " + text + strings.Repeat(" ", w-utf8.RuneCountInString(text)) + " │"
	}
	out := border("╭", "┬", "╮") + "│" + cell("Step", width) + cell("Result", 12) + cell("With", 14) + "\n" + border("├", "┼", "┤")
	for _, r := range rows {
		out += "│" + cell(r[0], width) + cell(r[1], 12) + cell(r[2], 14) + "\n"
	}
	return out + border("╰", "┴", "╯")
}

func TestTestNotification(t *testing.T) {
	sample := alert.Notification{Title: "AgentBell: test", Body: "If you can read this, desktop notifications work."}

	t.Run("SPEC-Alert-001-AC-37 agentbell test shows a sample Desktop notification, also when they are off", func(t *testing.T) {
		// The sample names the Origin of the folder test runs in: here <tmp>/proj, no terminal.
		proj := filepath.Join(t.TempDir(), "proj")
		sample := alert.Notification{Title: "AgentBell \u00b7 proj: test", Body: sample.Body}
		for _, tc := range []struct {
			name, config, want string
		}{
			{"notifications off", "", testTable(chimeRow, bellRow, shownRow) + offHint},
			{"notifications on", notificationsOn, testTable(chimeRow, bellRow, shownRow)},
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
				t.Errorf("%s: exit %d, stderr %q, stdout\n%s\nwant exit 0, no stderr and\n%s", tc.name, got.exit, got.stderr, got.stdout, tc.want)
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
			reason    string
		}{
			{"every notifier fails",
				func(shown *[]alert.Notification) []alert.Notifier {
					return []alert.Notifier{scriptedNotifier{"D-Bus", errors.New("no"), shown}, scriptedNotifier{"notify-send", errors.New("no"), shown}}
				},
				"every notifier failed"},
			{"no usable notifier",
				func(*[]alert.Notification) []alert.Notifier { return nil },
				"no usable notifier"},
		} {
			var played []string
			var shown []alert.Notification
			m := machine{
				config:    notificationsOn,
				players:   []alert.Player{scriptedPlayer{"pw-play", nil, &played}},
				notifiers: tc.notifiers(&shown),
			}

			got := m.run(t, "test")

			wantOut := testTable(chimeRow, bellRow, failRow) + "  ✗ Desktop notification  " + tc.reason + " (E_NOTIFIER)\n"
			wantErr := "agentbell: 1 of 3 test steps failed (E_TEST_FAILED)\n"
			if got.exit != 3 || got.stdout != wantOut || got.stderr != wantErr {
				t.Errorf("%s: exit %d, stderr %q, stdout\n%s\nwant exit 3, stderr %q and\n%s", tc.name, got.exit, got.stderr, got.stdout, wantErr, wantOut)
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
		if want := testTable(shownRow) + offHint; got.exit != 0 || got.stdout != want || len(played) != 0 || len(shown) != 1 {
			t.Errorf("--no-sound: exit %d, %d Sounds, %d notifications, stdout\n%s\nwant exit 0, none, one and\n%s", got.exit, len(played), len(shown), got.stdout, want)
		}

		got = m.run(t, "test", "--no-sound", "--json")
		if want := `{"schemaVersion":1,"steps":[{"step":"notification","sound":"","result":"shown","method":"D-Bus","code":""}],"failed":0}` + "\n"; got.exit != 0 || got.stdout != want {
			t.Errorf("--no-sound --json: exit %d, stdout %q; want exit 0 and %q", got.exit, got.stdout, want)
		}

		played, shown = nil, nil
		got = m.run(t, "test", "--no-notification")
		if want := testTable(chimeRow, bellRow); got.exit != 0 || got.stdout != want || len(played) != 2 || len(shown) != 0 {
			t.Errorf("--no-notification: exit %d, %d Sounds, %d notifications, stdout\n%s\nwant exit 0, two, none and\n%s", got.exit, len(played), len(shown), got.stdout, want)
		}

		played, shown = nil, nil
		got = m.run(t, "test", "--no-sound", "--no-notification")
		if got.exit != 2 || got.stdout != "" || !strings.Contains(got.stderr, "(E_USAGE)") || len(played) != 0 || len(shown) != 0 {
			t.Errorf("both: exit %d, stdout %q, stderr %q, %d Sounds, %d notifications; want exit 2 with E_USAGE and nothing done", got.exit, got.stdout, got.stderr, len(played), len(shown))
		}
	})
}

func TestShortSounds(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-65 test plays chime, bell and a chosen short Sound; --sound plays one Sound only", func(t *testing.T) {
		if got, want := config.BuiltInSounds(), sound.Names(); len(got) != len(want) || !slices.EqualFunc(got, want, func(r config.SoundRef, n string) bool { return string(r) == n }) {
			t.Fatalf("config.BuiltInSounds() = %q, sound.Names() = %q; want the same names", got, want)
		}
		var played []string
		m := machine{
			players: []alert.Player{scriptedPlayer{"pw-play", nil, &played}},
			config:  `{"sound": {"default": "ping", "error": "knock"}}`,
		}
		got := m.run(t, "test", "--no-notification")
		if want := []string{"pw-play chime", "pw-play bell", "pw-play ping", "pw-play knock"}; got.exit != 0 || !slices.Equal(played, want) {
			t.Errorf("test: exit %d, played %q; want exit 0 and %q\n%s%s", got.exit, played, want, got.stdout, got.stderr)
		}

		played = nil
		got = m.run(t, "test", "--sound", "wood", "--no-notification", "--json")
		if want := `{"schemaVersion":1,"steps":[{"step":"sound","sound":"wood","result":"played","method":"pw-play","code":""}],"failed":0}` + "\n"; got.exit != 0 || got.stdout != want || !slices.Equal(played, []string{"pw-play wood"}) {
			t.Errorf("--sound wood: exit %d, stdout %q, played %q; want exit 0, %q and wood only", got.exit, got.stdout, played, want)
		}

		played = nil
		for _, args := range [][]string{{"--sound", "song"}, {"--sound", "relative.wav"}, {"--sound", "ping", "--no-sound"}} {
			got = m.run(t, append([]string{"test"}, args...)...)
			if got.exit != 2 || !strings.Contains(got.stderr, "(E_USAGE)") || len(played) != 0 {
				t.Errorf("test %q: exit %d, stderr %q, played %q; want exit 2 with E_USAGE and nothing played", args, got.exit, got.stderr, played)
			}
		}
	})
}

// watchingPlayer fails for one Sound, and notes what stdout held each time it was asked to play.
type watchingPlayer struct {
	failFor string
	stdout  *bytes.Buffer
	seen    *[]string // stdout when each Sound was asked for
}

func (p watchingPlayer) Name() string { return "pw-play" }

func (p watchingPlayer) Play(_ context.Context, s alert.Sound) error {
	*p.seen = append(*p.seen, p.stdout.String())
	if s.Name == p.failFor {
		return errors.New("no")
	}
	return nil
}

func TestTestText(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-50 the test table row by row, the failed steps under it, with and without colour", func(t *testing.T) {
		notWAV := filepath.Join(t.TempDir(), "song.wav") // config takes .wav names only; inside it is no WAV
		if err := os.WriteFile(notWAV, []byte("ID3 not a WAV"), 0o600); err != nil {
			t.Fatal(err)
		}
		config, err := json.Marshal(map[string]any{"desktopNotification": map[string]any{"enabled": true}, "sound": map[string]any{"default": notWAV}})
		if err != nil {
			t.Fatal(err)
		}
		fileStep := `Sound "` + notWAV + `"`
		for _, colour := range []bool{true, false} {
			var stdout bytes.Buffer
			var seen []string
			var shown []alert.Notification
			m := machine{
				config:    string(config),
				players:   []alert.Player{watchingPlayer{failFor: "bell", stdout: &stdout, seen: &seen}},
				notifiers: []alert.Notifier{scriptedNotifier{"D-Bus", nil, &shown}},
				color:     colour,
				width:     200,
				stdout:    &stdout,
			}

			got := m.run(t, "test")

			wantErr := "agentbell: 2 of 4 test steps failed (E_TEST_FAILED)\n"
			if got.exit != 3 || got.stderr != wantErr {
				t.Errorf("colour %v: exit %d, stderr %q; want 3 and %q", colour, got.exit, got.stderr, wantErr)
			}
			// Each row is written before the next step starts: when bell is asked for, chime's row is there.
			if len(seen) != 2 || !strings.Contains(seen[1], `Sound "chime"`) || strings.Contains(seen[1], `Sound "bell"`) {
				t.Errorf("colour %v: stdout when bell was asked for: %q; want the head and chime's row only", colour, seen)
			}
			if !colour {
				want := testTable(chimeRow, [3]string{`Sound "bell"`, "✗ not played", "—"}, [3]string{fileStep, "✗ not played", "—"}, shownRow) +
					`  ✗ Sound "bell"  every player failed (E_SOUND_FAILED)` + "\n" +
					"  ✗ " + fileStep + "  not a WAV file (E_SOUND_FILE)\n"
				if got.stdout != want {
					t.Errorf("without colour, stdout\n%s\nwant\n%s", got.stdout, want)
				}
				if strings.Contains(got.stdout, "\x1b") {
					t.Errorf("without colour, stdout has an escape code: %q", got.stdout)
				}
				continue
			}
			for _, part := range []string{
				"\x1b[32m✓\x1b[0m played ",
				"\x1b[31m✗\x1b[0m not played ",
				"\x1b[32m✓\x1b[0m shown ",
				"  \x1b[31m✗\x1b[0m Sound \"bell\"  every player failed (E_SOUND_FAILED)\n",
			} {
				if !strings.Contains(got.stdout, part) {
					t.Errorf("with colour, stdout lacks %q:\n%q", part, got.stdout)
				}
			}
		}

		// EC-39: a path longer than an 80-column terminal wraps in the Step column, which is
		// narrowed to what is left (80 - 12 - 14 - 10 = 44), and in its line under the table, under
		// the step; every line fits.
		long := filepath.Join(t.TempDir(), strings.Repeat("a-folder-with-a-long-name/", 4), "sound.wav")
		if err := os.MkdirAll(filepath.Dir(long), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(long, []byte("ID3 not a WAV"), 0o600); err != nil {
			t.Fatal(err)
		}
		config, err = json.Marshal(map[string]any{"desktopNotification": map[string]any{"enabled": true}, "sound": map[string]any{"default": long}})
		if err != nil {
			t.Fatal(err)
		}
		var shown []alert.Notification
		var played []string
		m := machine{
			config:    string(config),
			players:   []alert.Player{scriptedPlayer{"pw-play", nil, &played}},
			notifiers: []alert.Notifier{scriptedNotifier{"D-Bus", nil, &shown}},
			width:     80,
		}
		got := m.run(t, "test")
		lines := strings.Split(strings.TrimSuffix(got.stdout, "\n"), "\n")
		if want := "╭" + strings.Repeat("─", 44+2) + "┬"; !strings.HasPrefix(lines[0], want) {
			t.Errorf("at 80 columns the table starts %q; want a Step column 44 wide", lines[0])
		}
		for _, line := range lines {
			if n := utf8.RuneCountInString(line); n > 80 {
				t.Errorf("a line of %d columns in an 80-column terminal: %q", n, line)
			}
		}
		if strings.Contains(got.stdout, "│ "+`Sound "`+long) {
			t.Errorf("the long path is not wrapped in its column:\n%s", got.stdout)
		}
	})

	t.Run("SPEC-Alert-001-AC-50 with no player, a bell that rang is bell only", func(t *testing.T) {
		var shown []alert.Notification
		m := machine{noPlayer: true, bell: true, config: notificationsOn, notifiers: []alert.Notifier{scriptedNotifier{"D-Bus", nil, &shown}}}
		got := m.run(t, "test")
		rows := testTable([3]string{`Sound "chime"`, "✗ bell only", "—"}, [3]string{`Sound "bell"`, "✗ bell only", "—"}, shownRow)
		if !strings.HasPrefix(got.stdout, rows+`  ✗ Sound "chime"  no usable player (E_NO_PLAYER)`+"\n") || got.bells != 2 {
			t.Errorf("no player with a bell: %d bells, stdout\n%s\nwant two bells and, first,\n%s", got.bells, got.stdout, rows)
		}
	})
}

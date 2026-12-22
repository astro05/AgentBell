// SPDX-License-Identifier: MIT

package e2e

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// playerSetup is an isolated environment for agentbell and what its fake players and notifiers wrote.
type playerSetup struct {
	environ  []string
	home     string
	player   string // the player agentbell will use first: the fake one, or Windows' own
	record   string // the file the fake players append to
	notifier string // the notifier agentbell will use: the fake one; "" on Windows
	shows    string // the file the fake notifiers append to
}

// testArgs is the argument list of `agentbell test <args>` on this OS. Windows' notifier is part
// of the OS, as its player is, and a test must not leave toasts and a registry key on the
// machine it runs on: the notification step is left out there. internal/alert has that step
// with a fake notifier, on every OS.
func testArgs(args ...string) []string {
	args = append([]string{"test"}, args...)
	if runtime.GOOS == "windows" {
		args = append(args, "--no-notification")
	}
	return args
}

// notificationSteps is how many notification steps `agentbell test` has with testArgs.
func notificationSteps() int {
	if runtime.GOOS == "windows" {
		return 0
	}
	return 1
}

// notificationOff is the hint that follows the steps while Desktop notifications are off.
const notificationOff = "ℹ Desktop notifications are off. Turn them on with: agentbell config set desktopNotification.enabled true\n"

// testTable is `agentbell test`'s table without colour (SPEC-Alert-001 D17), with rows of step,
// result and with: the head Step, Result, With; Step as wide as its longest label, the others 12.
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

// playedRow is the row of a Sound that played with the player.
func (s playerSetup) playedRow(name string) [3]string {
	return [3]string{`Sound "` + name + `"`, "✓ played", s.player}
}

// failedRow is the row of a Sound that wasn't played (result "✗ not played", or e.g. "✗ beep only").
func failedRow(name, result string) [3]string {
	return [3]string{`Sound "` + name + `"`, result, "—"}
}

// failure is the line under the table of a Sound step that failed.
func failure(name, reason, code string) string {
	return "  ✗ Sound \"" + name + "\"  " + reason + " (" + code + ")\n"
}

// notificationRows are the rows of the sample notification, shown, where there is that step.
func (s playerSetup) notificationRows() [][3]string {
	if runtime.GOOS == "windows" {
		return nil
	}
	return [][3]string{{"Desktop notification", "✓ shown", s.notifier}}
}

// offHint is the hint after the table while Desktop notifications are off (the default), where
// there is a notification step.
func offHint() string {
	if runtime.GOOS == "windows" {
		return ""
	}
	return notificationOff
}

// soundsAndNotification is the table of these Sound rows, then the notification's.
func (s playerSetup) soundsAndNotification(rows ...[3]string) string {
	return testTable(append(rows, s.notificationRows()...)...)
}

// shown reads the "<notifier>\t<title>\t<body>" lines the fake notifiers wrote.
func (s playerSetup) shown(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(s.shows)
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// alertHome is a temporary home folder for a test that makes background alerts. It is removed
// when the test ends, as t.TempDir's is, but tried for up to 5 s and without failing the test: a
// background alert is a process of its own and can still be writing its last file there for a
// moment after its log record, which is what the tests wait for. t.TempDir failed such a test
// with "directory not empty" (macOS, CI run 51121704186).
func alertHome(t *testing.T) string {
	t.Helper()
	home, err := os.MkdirTemp("", "agentbell-e2e-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		var err error
		for range 50 {
			if err = os.RemoveAll(home); err == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Logf("the temporary home is left behind: %v", err)
	})
	return home
}

// withPlayers gives agentbell a fresh home and, on Linux and macOS, a PATH that holds only the
// fake players named (none: no player at all) and a fake notifier. Windows' player and notifier
// are part of the OS and stay real. In WSL the test is skipped: there AgentBell plays through the
// Windows host, which no fake on PATH stands in for.
func withPlayers(t *testing.T, names ...string) playerSetup {
	t.Helper()
	skipInWSL(t)
	home := alertHome(t)
	s := playerSetup{environ: isolatedEnv(home), home: home, player: "PlaySound"}
	if runtime.GOOS == "windows" {
		return s
	}
	fake, err := os.ReadFile(filepath.Join("testdata", "fake-player.sh"))
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(bin, name), fake, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fake, err = os.ReadFile(filepath.Join("testdata", "fake-notifier.sh"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"notify-send", "osascript"} {
		if err := os.WriteFile(filepath.Join(bin, name), fake, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s.record, s.shows = filepath.Join(bin, "record"), filepath.Join(bin, "shown")
	s.player, s.notifier = "afplay", "osascript"
	if runtime.GOOS == "linux" {
		s.player, s.notifier = "pw-play", "notify-send"
	}
	s.environ = with(s.environ, map[string]string{
		"PATH":                 bin,
		"FAKE_PLAYER_RECORD":   s.record,
		"FAKE_NOTIFIER_RECORD": s.shows,
		// Linux: a PipeWire server "exists", and nothing else of this machine's audio does.
		"PIPEWIRE_REMOTE": "agentbell-test",
		"PULSE_SERVER":    "",
		"XDG_RUNTIME_DIR": "",
		// No session bus: the notifier is the program on PATH.
		"DBUS_SESSION_BUS_ADDRESS": "",
	})
	return s
}

// played reads the "<player> <file>" lines the fake players wrote.
func (s playerSetup) played(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(s.record)
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// wavFile writes a WAV file of silence, length long, as <dir>/<name>, and returns its path.
func wavFile(t *testing.T, dir, name string, length time.Duration) string {
	t.Helper()
	const rate = 8000 // 8-bit mono: one byte a sample
	le := binary.LittleEndian
	data := bytes.Repeat([]byte{0x80}, int(length.Seconds()*rate)) // 8-bit silence is the middle value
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
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, file, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTestCommand(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-37 agentbell test plays each Sound, shows a notification, and says how", func(t *testing.T) {
		s := withPlayers(t, "pw-play", "afplay")

		r, _ := hookWith(t, s.environ, nil, inFolder(t, "proj", testArgs()...))

		want := s.soundsAndNotification(s.playedRow("chime"), s.playedRow("bell")) + offHint()
		if runtime.GOOS == "windows" && r.code != 0 {
			// A machine without an audio device (GitHub's runner): Windows beeps instead (A3).
			if r.code != 1 || strings.Count(r.stdout, "(E_SOUND_FAILED)") != 2 || !strings.Contains(r.stderr, "2 of 2 test steps failed (E_TEST_FAILED)") {
				t.Fatalf("got exit %d, stdout %q, stderr %q; want the Sounds played, or two E_SOUND_FAILED steps and exit 1", r.code, r.stdout, r.stderr)
			}
			return
		}
		if r.code != 0 || r.stdout != want || r.stderr != "" {
			t.Fatalf("got exit %d, stdout %q, stderr %q; want exit 0, stdout %q and no stderr", r.code, r.stdout, r.stderr, want)
		}
		if runtime.GOOS == "windows" {
			return // PlaySound plays the built-in Sounds from memory: nothing more to see
		}

		// The player got each built-in Sound as a WAV file in AgentBell's cache folder.
		played := s.played(t)
		if len(played) != 2 {
			t.Fatalf("the fake player ran as %q; want once per Sound", played)
		}
		sounds := filepath.Join(s.home, ".cache", "agentbell", "sounds")
		for i, name := range []string{"chime", "bell"} {
			file := regexp.MustCompile(`^` + regexp.QuoteMeta(s.player+" "+filepath.Join(sounds, name)) + `-[0-9a-f]{12}\.wav$`)
			if !file.MatchString(played[i]) {
				t.Errorf("run %d of the player: %q; want %s with %s-<hash>.wav in %s", i+1, played[i], s.player, name, sounds)
				continue
			}
			if b, err := os.ReadFile(strings.TrimPrefix(played[i], s.player+" ")); err != nil || !bytes.HasPrefix(b, []byte("RIFF")) {
				t.Errorf("%s: the file the player got is not a WAV file (read error: %v)", name, err)
			}
		}
		// The notifier got the sample notification, though Desktop notifications are off (D10).
		if got, want := s.shown(t), []string{s.notifier + "\tAgentBell \u00b7 proj: test\tIf you can read this, desktop notifications work."}; !slices.Equal(got, want) {
			t.Errorf("the fake notifier ran as %q; want %q", got, want)
		}
	})

	t.Run("SPEC-Alert-001-AC-37 agentbell test also plays the Sound files the user chose", func(t *testing.T) {
		s := withPlayers(t, "pw-play", "afplay")
		s.environ = with(s.environ, map[string]string{configVar: filepath.Join(s.home, "config.json")})
		set := func(key, value string) {
			t.Helper()
			if r := runIn(t, s.environ, agentbell, "config", "set", key, value); r.code != 0 {
				t.Fatalf("config set %s %s: exit %d, stderr %q", key, value, r.code, r.stderr)
			}
		}
		// A step's row when its Sound plays: on a Windows machine without an audio device
		// (GitHub's runner) the OS beeps instead, and the step counts as failed (A3), with a line
		// under the table.
		beeps := false
		row := func(name string) [3]string {
			if beeps {
				return failedRow(name, "✗ beep only")
			}
			return s.playedRow(name)
		}
		beeped := func(names ...string) string {
			out := ""
			for _, name := range names {
				if beeps {
					out += failure(name, "Windows played its default beep instead", "E_SOUND_FAILED")
				}
			}
			return out
		}
		failed := func(n, of int) string {
			return "agentbell: " + strconv.Itoa(n) + " of " + strconv.Itoa(of) + " test steps failed (E_TEST_FAILED)\n"
		}
		// A folder with a space and letters outside ASCII (EC-30).
		sounds := filepath.Join(t.TempDir(), "José Núñez", "Música 🔔")
		own := wavFile(t, sounds, "my sound.wav", 200*time.Millisecond)
		set("sound.done", own)
		set("sound.error", own) // the same file for two Events: one step

		r := runIn(t, s.environ, agentbell, testArgs()...)

		beeps = runtime.GOOS == "windows" && r.code != 0
		wantCode, wantErr := 0, ""
		if beeps {
			wantCode, wantErr = 1, failed(3, 3)
		}
		if want := s.soundsAndNotification(row("chime"), row("bell"), row(own)) + beeped("chime", "bell", own) + offHint(); r.code != wantCode || r.stdout != want || r.stderr != wantErr {
			t.Fatalf("got exit %d, stdout %q, stderr %q; want exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr, wantCode, want, wantErr)
		}
		if runtime.GOOS != "windows" {
			// The player got the user's file itself, not a copy.
			if got := s.played(t); len(got) != 3 || got[2] != s.player+" "+own {
				t.Errorf("the fake player ran as %q; want three runs, the last with %q", got, own)
			}
		}

		// Files that can't be played: one that is no WAV file, and one that has gone since it was chosen.
		mp3 := filepath.Join(sounds, "song.wav")
		writeFile(t, mp3, "ID3\x04\x00\x00\x00\x00\x00\x00\xff\xfb\x90\x00 not a WAV")
		gone := wavFile(t, sounds, "gone.wav", 200*time.Millisecond)
		set("sound.default", mp3)
		set("sound.waiting", gone)
		if err := os.Remove(gone); err != nil {
			t.Fatal(err)
		}

		r = runIn(t, s.environ, agentbell, testArgs()...)

		// In the order default, done, waiting, error, after the built-in Sounds.
		want := s.soundsAndNotification(row("chime"), row("bell"), failedRow(mp3, "✗ not played"), row(own), failedRow(gone, "✗ not played"))
		if beeps {
			want += beeped("chime", "bell") + failure(mp3, "not a WAV file", "E_SOUND_FILE") + beeped(own) + failure(gone, "file not found", "E_SOUND_FILE")
		} else {
			want += failure(mp3, "not a WAV file", "E_SOUND_FILE") + failure(gone, "file not found", "E_SOUND_FILE")
		}
		want += offHint()
		steps := 5 + notificationSteps()
		wantCode, wantErr = 3, failed(2, steps)
		if beeps {
			wantCode, wantErr = 1, failed(5, 5)
		}
		if r.code != wantCode || r.stdout != want || r.stderr != wantErr {
			t.Errorf("with two unusable files: exit %d, stdout %q, stderr %q; want exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr, wantCode, want, wantErr)
		}

		r = runIn(t, s.environ, agentbell, testArgs("--json")...)
		var doc testDocument
		if err := json.Unmarshal([]byte(r.stdout), &doc); err != nil {
			t.Fatalf("test --json: stdout %q is not one JSON document: %v", r.stdout, err)
		}
		unusable := func(name string) testStep {
			return testStep{Step: "sound", Sound: name, Result: "failed", Method: "", Code: "E_SOUND_FILE"}
		}
		if len(doc.Steps) != steps || doc.Steps[2] != unusable(mp3) || doc.Steps[3].Sound != own || doc.Steps[3].Code == "E_SOUND_FILE" || doc.Steps[4] != unusable(gone) || r.code != wantCode {
			t.Errorf("test --json: exit %d, steps %+v; want exit %d and, after chime and bell, %+v, the step of %q, and %+v", r.code, doc.Steps, wantCode, unusable(mp3), own, unusable(gone))
		}
	})

	t.Run("SPEC-Alert-001-AC-38 agentbell test reports failed steps, as text and as JSON", func(t *testing.T) {
		// The document of a run where everything works, on every OS.
		s := withPlayers(t, "pw-play", "afplay")
		r := runIn(t, s.environ, agentbell, testArgs("--json")...)
		var doc testDocument
		if err := json.Unmarshal([]byte(r.stdout), &doc); err != nil {
			t.Fatalf("test --json: stdout %q is not one JSON document: %v", r.stdout, err)
		}
		if doc.SchemaVersion != 1 || len(doc.Steps) != 2+notificationSteps() || doc.Steps[0].Step != "sound" || doc.Steps[0].Sound != "chime" || doc.Steps[1].Step != "sound" || doc.Steps[1].Sound != "bell" {
			t.Fatalf("test --json: got %+v; want schemaVersion 1 and the steps sound chime, sound bell, then the notification where there is a fake notifier", doc)
		}
		notified := testStep{Step: "notification", Sound: "", Result: "shown", Method: s.notifier, Code: ""}
		if runtime.GOOS != "windows" && doc.Steps[2] != notified {
			t.Errorf("test --json: last step %+v; want %+v", doc.Steps[2], notified)
		}
		worked := testStep{Step: "sound", Sound: "chime", Result: "played", Method: s.player, Code: ""}
		beeped := testStep{Step: "sound", Sound: "chime", Result: "beep", Method: "PlaySound", Code: "E_SOUND_FAILED"}
		switch {
		case doc.Steps[0] == worked:
			if r.code != 0 || doc.Failed != 0 || r.stderr != "" {
				t.Errorf("test --json, working: exit %d, failed %d, stderr %q; want 0, 0 and none", r.code, doc.Failed, r.stderr)
			}
		case runtime.GOOS == "windows" && doc.Steps[0] == beeped: // no audio device (A3)
			if r.code != 1 || doc.Failed != 2 {
				t.Errorf("test --json, beeping: exit %d, failed %d; want 1 and 2", r.code, doc.Failed)
			}
		default:
			t.Errorf("test --json: first step %+v; want %+v", doc.Steps[0], worked)
		}

		// Nothing left to test is a mistake in the command, on every OS.
		r = runIn(t, s.environ, agentbell, "test", "--no-sound", "--no-notification")
		if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "(E_USAGE)") {
			t.Errorf("--no-sound --no-notification: exit %d, stdout %q, stderr %q; want exit 2 with E_USAGE", r.code, r.stdout, r.stderr)
		}

		if runtime.GOOS == "windows" {
			return // Windows' own player can't be made to fail from here; its failure is AC-26
		}

		// Every player fails, and the notifier works: some steps failed.
		failing := with(s.environ, map[string]string{"FAKE_PLAYER_FAILS": "all"})
		r = runIn(t, failing, agentbell, "test")
		noSounds := [][3]string{failedRow("chime", "✗ not played"), failedRow("bell", "✗ not played")}
		noSoundLines := failure("chime", "every player failed", "E_SOUND_FAILED") + failure("bell", "every player failed", "E_SOUND_FAILED")
		wantOut := s.soundsAndNotification(noSounds...) + noSoundLines + offHint()
		wantErr := "agentbell: 2 of 3 test steps failed (E_TEST_FAILED)\n"
		if r.code != 3 || r.stdout != wantOut || r.stderr != wantErr {
			t.Errorf("every player fails: exit %d, stdout %q, stderr %q; want exit 3, %q and %q", r.code, r.stdout, r.stderr, wantOut, wantErr)
		}

		r = runIn(t, failing, agentbell, "test", "--json")
		wantDoc := `{"schemaVersion":1,"steps":[` +
			`{"step":"sound","sound":"chime","result":"failed","method":"","code":"E_SOUND_FAILED"},` +
			`{"step":"sound","sound":"bell","result":"failed","method":"","code":"E_SOUND_FAILED"},` +
			`{"step":"notification","sound":"","result":"shown","method":"` + s.notifier + `","code":""}],"failed":2}` + "\n"
		if r.code != 3 || r.stdout != wantDoc || r.stderr != wantErr {
			t.Errorf("every player fails, --json: exit %d, stdout %q, stderr %q; want exit 3, %q and %q", r.code, r.stdout, r.stderr, wantDoc, wantErr)
		}

		// Everything fails.
		nothing := with(failing, map[string]string{"FAKE_NOTIFIER_FAILS": "all"})
		r = runIn(t, nothing, agentbell, "test")
		wantOut = testTable(append(noSounds, [3]string{"Desktop notification", "✗ not shown", "—"})...) + noSoundLines +
			"  ✗ Desktop notification  every notifier failed (E_NOTIFIER)\n" + notificationOff
		wantErr = "agentbell: 3 of 3 test steps failed (E_TEST_FAILED)\n"
		if r.code != 1 || r.stdout != wantOut || r.stderr != wantErr {
			t.Errorf("everything fails: exit %d, stdout %q, stderr %q; want exit 1, %q and %q", r.code, r.stdout, r.stderr, wantOut, wantErr)
		}

		r = runIn(t, nothing, agentbell, "test", "--json")
		wantDoc = `{"schemaVersion":1,"steps":[` +
			`{"step":"sound","sound":"chime","result":"failed","method":"","code":"E_SOUND_FAILED"},` +
			`{"step":"sound","sound":"bell","result":"failed","method":"","code":"E_SOUND_FAILED"},` +
			`{"step":"notification","sound":"","result":"failed","method":"","code":"E_NOTIFIER"}],"failed":3}` + "\n"
		if r.code != 1 || r.stdout != wantDoc || r.stderr != wantErr {
			t.Errorf("everything fails, --json: exit %d, stdout %q, stderr %q; want exit 1, %q and %q", r.code, r.stdout, r.stderr, wantDoc, wantErr)
		}

		// One Sound of two fails.
		r = runIn(t, with(s.environ, map[string]string{"FAKE_PLAYER_FAILS": "bell"}), agentbell, "test")
		wantOut = s.soundsAndNotification(s.playedRow("chime"), failedRow("bell", "✗ not played")) +
			failure("bell", "every player failed", "E_SOUND_FAILED") + offHint()
		wantErr = "agentbell: 1 of 3 test steps failed (E_TEST_FAILED)\n"
		if r.code != 3 || r.stdout != wantOut || r.stderr != wantErr {
			t.Errorf("the bell fails: exit %d, stdout %q, stderr %q; want exit 3, %q and %q", r.code, r.stdout, r.stderr, wantOut, wantErr)
		}

		// No usable player: the terminal bell stands in where there is a terminal (not in CI),
		// and the step still counts as failed.
		wantErr = "agentbell: 2 of 3 test steps failed (E_TEST_FAILED)\n"
		none := withPlayers(t)
		r = runIn(t, none.environ, agentbell, "test", "--json")
		if err := json.Unmarshal([]byte(r.stdout), &doc); err != nil {
			t.Fatalf("no player, --json: stdout %q is not one JSON document: %v", r.stdout, err)
		}
		if r.code != 3 || doc.Failed != 2 || len(doc.Steps) != 3 || r.stderr != wantErr {
			t.Fatalf("no player, --json: exit %d, %d steps, failed %d, stderr %q; want 3, 3, 2 and %q", r.code, len(doc.Steps), doc.Failed, r.stderr, wantErr)
		}
		for _, step := range doc.Steps[:2] {
			if (step.Result != "bell" && step.Result != "failed") || step.Method != "" || step.Code != "E_NO_PLAYER" {
				t.Errorf("no player, --json: step %+v; want result bell or failed, no method, code E_NO_PLAYER", step)
			}
		}

		// Without the notification, every step fails.
		r = runIn(t, none.environ, agentbell, "test", "--no-notification")
		// Where agentbell has a terminal (go test run from a shell), the bell rings and the step is
		// "bell only"; in CI there is none, and it is "not played". The JSON above said which.
		result := "✗ not played"
		if doc.Steps[0].Result == "bell" {
			result = "✗ bell only"
		}
		silent := [][3]string{failedRow("chime", result), failedRow("bell", result)}
		silentLines := failure("chime", "no usable player", "E_NO_PLAYER") + failure("bell", "no usable player", "E_NO_PLAYER")
		hint := ""
		if runtime.GOOS == "linux" {
			hint = "ℹ Install one of: pw-play (PipeWire), paplay (PulseAudio), aplay (ALSA)\n"
		}
		wantOut = testTable(silent...) + silentLines + hint
		if wantErr := "agentbell: 2 of 2 test steps failed (E_TEST_FAILED)\n"; r.code != 1 || r.stdout != wantOut || r.stderr != wantErr {
			t.Errorf("no player, --no-notification: exit %d, stdout %q, stderr %q; want exit 1, %q and %q", r.code, r.stdout, r.stderr, wantOut, wantErr)
		}

		// The text ends with the hint about players.
		r = runIn(t, none.environ, agentbell, "test")
		if want := none.soundsAndNotification(silent...) + silentLines + notificationOff + hint; r.code != 3 || r.stdout != want || r.stderr != wantErr {
			t.Errorf("no player: exit %d, stdout %q, stderr %q; want exit 3, %q and %q", r.code, r.stdout, r.stderr, want, wantErr)
		}

		// Only the notification.
		r = runIn(t, none.environ, agentbell, "test", "--no-sound")
		if want := none.soundsAndNotification() + notificationOff; r.code != 0 || r.stdout != want || r.stderr != "" {
			t.Errorf("no player, --no-sound: exit %d, stdout %q, stderr %q; want exit 0, %q and no stderr", r.code, r.stdout, r.stderr, want)
		}
	})
}

// testDocument is the `test --json` document (SPEC-Alert-001 §3.2).
type testDocument struct {
	SchemaVersion int        `json:"schemaVersion"`
	Steps         []testStep `json:"steps"`
	Failed        int        `json:"failed"`
}

type testStep struct {
	Step   string `json:"step"`
	Sound  string `json:"sound"`
	Result string `json:"result"`
	Method string `json:"method"`
	Code   string `json:"code"`
}

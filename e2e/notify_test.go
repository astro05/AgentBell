// SPDX-License-Identifier: MIT

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// hook runs agentbell the way an Agent runs a Hook, and times it from start to exit. With feed,
// stdin is a pipe: feed writes to it, and unless feed closes it, it stays open until agentbell
// has exited. Without feed, stdin is the null device.
func hook(t *testing.T, s playerSetup, feed func(stdin io.WriteCloser), args ...string) (result, time.Duration) {
	t.Helper()
	return hookWith(t, s.environ, feed, func(ctx context.Context) *exec.Cmd {
		return exec.CommandContext(ctx, agentbell, args...)
	})
}

// hookWith is hook for a process the caller builds, e.g. a shell that runs agentbell.
func hookWith(t *testing.T, environ []string, feed func(stdin io.WriteCloser), build func(context.Context) *exec.Cmd) (result, time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), runTimeout)
	defer cancel()
	cmd := build(ctx)
	args := cmd.Args[1:]
	cmd.Env = environ
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	var stdin io.WriteCloser
	if feed != nil {
		var err error
		if stdin, err = cmd.StdinPipe(); err != nil {
			t.Fatal(err)
		}
	}

	started := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if feed != nil {
		go feed(stdin)
	}
	err := cmd.Wait()
	took := time.Since(started)
	if stdin != nil {
		_ = stdin.Close()
	}
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if ctx.Err() != nil || !errors.As(err, &exit) {
			t.Fatalf("agentbell %s: %v", strings.Join(args, " "), errors.Join(err, ctx.Err()))
		}
		code = exit.ExitCode()
	}
	return result{stdout.String(), stderr.String(), code}, took
}

// inFolder builds agentbell with args to run in folder, made first under the test's temp folder.
func inFolder(t *testing.T, name string, args ...string) func(context.Context) *exec.Cmd {
	t.Helper()
	folder := filepath.Join(t.TempDir(), name)
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	return func(ctx context.Context) *exec.Cmd {
		cmd := exec.CommandContext(ctx, agentbell, args...)
		cmd.Dir = folder
		return cmd
	}
}

// silent reports a hook run that an Agent would notice: INV-01.
func (r result) silent(t *testing.T, what string) {
	t.Helper()
	if r.code != 0 || r.stdout != "" || r.stderr != "" {
		t.Errorf("%s: exit %d, stdout %q, stderr %q; want exit 0 and no output", what, r.code, r.stdout, r.stderr)
	}
}

// logFile is where AgentBell keeps its log for the home folder of isolatedEnv.
func logFile(home string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(home, "AppData", "Local", "agentbell", "agentbell.log")
	}
	return filepath.Join(home, ".local", "state", "agentbell", "agentbell.log")
}

// records reads the log's records of one command, without their time and duration.
func records(home, cmd string) []string {
	b, err := os.ReadFile(logFile(home))
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		_, record, _ := strings.Cut(line, " ") // without the time
		record, _, _ = strings.Cut(record, " duration_ms=")
		if strings.Contains(record, " cmd="+cmd+" ") {
			out = append(out, record)
		}
	}
	return out
}

// backgroundAlerts waits until the background alert processes of n Alerts have finished and
// logged, and returns their records. A test also waits for them so that nothing is still writing
// into its temporary home folder when the test ends.
func backgroundAlerts(t *testing.T, home string, n int) []string {
	t.Helper()
	var got []string
	for range 500 { // at most 10 s
		if got = records(home, "alert"); len(got) >= n {
			return got
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the log has %d records of background alerts (%q); want %d", len(got), got, n)
	return nil
}

// withNotifications turns Desktop notifications on for s, on Linux and macOS: there the notifier
// is a fake one. Windows' notifier is part of the OS, and a test must not leave toasts on the
// machine it runs on; internal/alert has _alert with a fake notifier on every OS.
func withNotifications(t *testing.T, s playerSetup) (playerSetup, bool) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return s, false
	}
	return configured(t, s, `{"desktopNotification": {"enabled": true}}`), true
}

// configured gives s a config file that holds settings.
func configured(t *testing.T, s playerSetup, settings string) playerSetup {
	t.Helper()
	config := filepath.Join(s.home, "config.json")
	writeFile(t, config, settings)
	s.environ = with(s.environ, map[string]string{configVar: config})
	return s
}

// noCooldown is the setting for a test that gives several Alerts for one Agent in a row.
const noCooldown = `"cooldownSeconds": 0`

// notified is the record of a background alert that showed its Desktop notification.
func notified(s playerSetup, agent, event string) string {
	return "level=info cmd=alert agent=" + agent + " event=" + event + " outcome=notification-shown:" + s.notifier + " code="
}

// played is the outcome of a background alert that played its Sound on this machine. A Windows
// machine without an audio device (GitHub's runner) beeps instead (A3).
func played(s playerSetup, agent, event string) []string {
	ok := "level=info cmd=alert agent=" + agent + " event=" + event + " outcome=sound-played:" + s.player + " code="
	if runtime.GOOS != "windows" {
		return []string{ok}
	}
	return []string{ok, "level=error cmd=alert agent=" + agent + " event=" + event + " outcome=sound-beep code=E_SOUND_FAILED"}
}

// heldUp tells whether one notify's time says nothing, so that it is measured again: over
// INV-02's 500 ms but under 1.5 s, in the first or second of at most 3 runs. The time holds the
// start of the agentbell process, which a shared CI runner's scheduler can hold up (801 ms and
// 576 ms on macOS in CI run 51121704186, see AC-02's test); a notify that waited for its stdin
// would take as long in every run. It reports a run over 1.5 s, and a third run over 500 ms.
func heldUp(t *testing.T, what string, took time.Duration, attempt int) bool {
	t.Helper()
	const limit, ceiling, attempts = 500 * time.Millisecond, 1500 * time.Millisecond, 3
	switch {
	case took <= limit:
		return false
	case took > ceiling:
		t.Errorf("%s: notify took %v; want at most %v in any run, held up or not (INV-02)", what, took, ceiling)
		return false
	case attempt >= attempts:
		t.Errorf("%s: notify took %v, over %v in each of %d runs; want at most %v (INV-02)", what, took, limit, attempts, limit)
		return false
	}
	t.Logf("%s: notify took %v, over INV-02's %v: taken as held up by the runner, measuring again (run %d of %d)", what, took, limit, attempt, attempts)
	return true
}

func TestNotifyStdin(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-03 a stdin that never ends doesn't hold notify", func(t *testing.T) {
		for name, feed := range map[string]func(io.WriteCloser){
			"a pipe held open":         func(io.WriteCloser) {},
			"half a document, stalled": func(stdin io.WriteCloser) { _, _ = io.WriteString(stdin, `{"session_id":`) },
		} {
			for attempt := 1; ; attempt++ {
				s := withPlayers(t, "pw-play", "afplay")

				r, took := hook(t, s, feed, "notify", "--agent", "x", "--event", "waiting")

				r.silent(t, name)
				want := []string{"level=warn cmd=notify agent=x event=waiting outcome=handed-off code=E_PAYLOAD_LIMIT"}
				if got := records(s.home, "notify"); !slices.Equal(got, want) {
					t.Errorf("%s: the log has %q; want %q", name, got, want)
				}
				if got := backgroundAlerts(t, s.home, 1); len(got) != 1 || !slices.Contains(played(s, "x", "waiting"), got[0]) {
					t.Errorf("%s: the background alert logged %q; want one of %q", name, got, played(s, "x", "waiting"))
				}
				if !heldUp(t, name, took, attempt) {
					break
				}
			}
		}
	})

	t.Run("SPEC-Alert-001-AC-04 a payload over 1 MiB is ignored", func(t *testing.T) {
		s := withPlayers(t, "pw-play", "afplay")
		flood := func(stdin io.WriteCloser) {
			_, _ = stdin.Write(append([]byte(`{"big":"`), bytes.Repeat([]byte("x"), 2<<20)...)) // 2 MiB
			_, _ = io.WriteString(stdin, `"}`)
			_ = stdin.Close()
		}

		r, took := hook(t, s, flood, "notify", "--event", "done")
		for attempt := 1; heldUp(t, "2 MiB on stdin", took, attempt); attempt++ {
			backgroundAlerts(t, s.home, 1) // the run given up: nothing of it is left running
			s = withPlayers(t, "pw-play", "afplay")
			r, took = hook(t, s, flood, "notify", "--event", "done")
		}

		r.silent(t, "2 MiB on stdin")
		want := []string{"level=warn cmd=notify agent= event=done outcome=handed-off code=E_PAYLOAD_LIMIT"}
		if got := records(s.home, "notify"); !slices.Equal(got, want) {
			t.Errorf("the log has %q; want %q", got, want)
		}
		backgroundAlerts(t, s.home, 1)
	})
}

func TestNotifyByHand(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-05 notify typed by hand gives a done Alert for no Agent", func(t *testing.T) {
		s, notifications := withNotifications(t, withPlayers(t, "pw-play", "afplay"))

		r, _ := hookWith(t, s.environ, nil, inFolder(t, "run", "notify")) // stdin: the null device

		r.silent(t, "notify")
		if got, want := records(s.home, "notify"), []string{"level=info cmd=notify agent= event=done outcome=handed-off code="}; !slices.Equal(got, want) {
			t.Errorf("the log has %q; want %q", got, want)
		}
		if !notifications {
			if got := backgroundAlerts(t, s.home, 1); len(got) != 1 || !slices.Contains(played(s, "", "done"), got[0]) {
				t.Errorf("the background alert logged %q; want one of %q", got, played(s, "", "done"))
			}
			return
		}
		// The Sound and the notification: a record each, in the order they ended.
		got := backgroundAlerts(t, s.home, 2)
		slices.Sort(got)
		if want := []string{notified(s, "", "done"), played(s, "", "done")[0]}; !slices.Equal(got, want) {
			t.Errorf("the background alert logged %q; want %q", got, want)
		}
		// The Origin: the folder agentbell runs in, and no terminal.
		if got, want := s.shown(t), []string{s.notifier + "\tAgentBell \u00b7 run: finished\tThe agent finished its turn."}; !slices.Equal(got, want) {
			t.Errorf("the fake notifier ran as %q; want %q", got, want)
		}
	})
}

func TestNotifyIsSilent(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-01 notify exits 0 and prints nothing, whatever it is given", func(t *testing.T) {
		send := func(text string) func(io.WriteCloser) {
			return func(stdin io.WriteCloser) {
				_, _ = io.WriteString(stdin, text)
				_ = stdin.Close()
			}
		}
		// One record per call: an input that was ignored shows as its code on the Alert's record.
		handedOff := func(agent string, code string) []string {
			level := "info"
			if code != "" {
				level = "warn"
			}
			return []string{"level=" + level + " cmd=notify agent=" + agent + " event=done outcome=handed-off code=" + code}
		}
		for _, tc := range []struct {
			name  string
			args  []string
			stdin func(io.WriteCloser)
			log   []string
		}{
			{"no arguments", []string{"notify"}, nil, handedOff("", "")},
			{"a valid payload", []string{"notify", "--agent", "claude-code", "--event", "done"}, send(`{"hook_event_name":"Stop"}`), handedOff("claude-code", "")},
			{"--event finish", []string{"notify", "--event", "finish"}, nil, handedOff("", "E_NOTIFY_INPUT")},
			{"--verbose", []string{"notify", "--verbose"}, nil, handedOff("", "")},
			{"invalid JSON on stdin", []string{"notify"}, send("this is not JSON"), handedOff("", "E_NOTIFY_INPUT")},
			// An unknown flag: logged, and no Alert (D11).
			{"--bogus", []string{"notify", "--bogus"}, nil, []string{"level=warn cmd=notify agent= event= outcome=error code=E_USAGE"}},
		} {
			s := withPlayers(t, "pw-play", "afplay")

			r, _ := hook(t, s, tc.stdin, tc.args...)

			r.silent(t, tc.name)
			if got := records(s.home, "notify"); !slices.Equal(got, tc.log) {
				t.Errorf("%s: the log has %q; want %q", tc.name, got, tc.log)
			}
			if tc.name == "--bogus" {
				time.Sleep(300 * time.Millisecond) // long enough for a background alert to show up
				if got := records(s.home, "alert"); len(got) != 0 || len(s.played(t)) != 0 {
					t.Errorf("--bogus: an Alert was given (log %q, players %q); want none", got, s.played(t))
				}
				continue
			}
			backgroundAlerts(t, s.home, 1)
		}

		// A config file that can't be read: the Alert is given as on a machine without one, and
		// the file is left as it is.
		s := withPlayers(t, "pw-play", "afplay")
		const broken = `{ "sound": { "enabled": false, ` // off, had it been readable
		config := filepath.Join(s.home, "config.json")
		writeFile(t, config, broken)
		s.environ = with(s.environ, map[string]string{configVar: config})
		r, _ := hook(t, s, nil, "notify", "--agent", "claude-code")
		r.silent(t, "a broken config file")
		if got := records(s.home, "notify"); !slices.Equal(got, handedOff("claude-code", "")) {
			t.Errorf("a broken config file: the log has %q; want %q", got, handedOff("claude-code", ""))
		}
		if got := backgroundAlerts(t, s.home, 1); !slices.Contains(played(s, "claude-code", "done"), got[0]) {
			t.Errorf("a broken config file: the background alert logged %q; want one of %q", got, played(s, "claude-code", "done"))
		}
		if got := readFile(t, config); got != broken {
			t.Errorf("a broken config file: it now holds %q; want it untouched", got)
		}

		// A state folder that can't be written: a file is in its place. No log, and still silent.
		s = withPlayers(t, "pw-play", "afplay")
		state := filepath.Dir(logFile(s.home))
		if err := os.MkdirAll(filepath.Dir(state), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(state, []byte("in the way"), 0o644); err != nil {
			t.Fatal(err)
		}
		r, _ = hook(t, s, nil, "notify", "--agent", "claude-code")
		r.silent(t, "a state folder that can't be written")
		if runtime.GOOS != "windows" { // the Alert still happens; only a fake player can show it
			for range 250 {
				if len(s.played(t)) == 1 {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			if got := s.played(t); len(got) != 1 {
				t.Errorf("a state folder that can't be written: the players ran as %q; want the Sound played once", got)
			}
		} else {
			time.Sleep(2 * time.Second) // let the real Sound end before the next test
		}
	})
}

func TestNotifyReturnsAtOnce(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-02 notify exits within 300 ms (median) and 500 ms (each) while the player and the notifier hang", func(t *testing.T) {
		s, notifications := withPlayers(t, "pw-play", "afplay"), runtime.GOOS != "windows"
		if notifications { // the fake notifier of Linux and macOS (withNotifications)
			s = configured(t, s, `{"desktopNotification": {"enabled": true}, `+noCooldown+`}`)
		} else {
			s = configured(t, s, `{`+noCooldown+`}`)
		}
		beats, shows := t.TempDir(), t.TempDir()                                                                 // apart: the child of each writes a file called child
		s.environ = with(s.environ, map[string]string{"FAKE_PLAYER_HANGS": beats, "FAKE_NOTIFIER_HANGS": shows}) // Linux and macOS

		// The measured time holds the start of the agentbell process, which a shared CI runner's
		// scheduler can hold up: 772 ms once on macOS (CI run 50756107467), 667 ms and 595 ms in
		// one batch (release run 51081968425), each with a median near 100 ms. A notify that waited
		// for the hanging player or notifier would take seconds, in every run. So up to heldUp
		// runs may pass INV-02's 500 ms, none may pass ceiling, and the median gate stays.
		const (
			runs    = 10
			heldUp  = 3
			ceiling = 1500 * time.Millisecond
		)
		var took []time.Duration
		late := 0
		for range runs {
			r, d := hook(t, s, func(stdin io.WriteCloser) {
				_, _ = io.WriteString(stdin, `{"hook_event_name":"Stop"}`)
				_ = stdin.Close()
			}, "notify", "--agent", "claude-code")
			r.silent(t, "notify")
			took = append(took, d)
			switch {
			case d > ceiling:
				t.Errorf("notify took %v; want at most %v in every run, held up or not: it must never wait for a player or notifier (INV-02)", d, ceiling)
			case d > 500*time.Millisecond:
				if late++; late > heldUp {
					t.Errorf("notify took %v, the %d. run of %d over 500 ms; want at most %d held up by the runner (INV-02)", d, late, runs, heldUp)
				} else {
					t.Logf("notify took %v, over INV-02's 500 ms: taken as held up by the runner (%d of at most %d)", d, late, heldUp)
				}
			}
			// The player belongs to the background: notify is gone, and the player is at work.
			if runtime.GOOS != "windows" && len(took) == 1 {
				if player, child := alive(beats, 2*time.Second); !player || !child {
					t.Errorf("after notify exited, the hanging player runs: %v, its child: %v; want both", player, child)
				}
				if notifier, child := beating(shows, "notifier", 2*time.Second); notifications && (!notifier || !child) {
					t.Errorf("after notify exited, the hanging notifier runs: %v, its child: %v; want both", notifier, child)
				}
			}
		}
		slices.Sort(took)
		median := (took[runs/2-1] + took[runs/2]) / 2
		t.Logf("notify, closed stdin, %d runs: median %v, slowest %v", runs, median, took[runs-1])
		if median > 300*time.Millisecond {
			t.Errorf("notify took %v at the median of %d runs; want at most 300 ms", median, runs)
		}

		if got := records(s.home, "notify"); len(got) != runs {
			t.Errorf("the log has %d notify records; want %d", len(got), runs)
		}
		// Every background alert ends: the hanging players are killed at their cap, and the
		// hanging notifiers at the deadline of _alert.
		want := runs
		if notifications {
			want = 2 * runs
		}
		const stopped = "level=error cmd=alert agent=claude-code event=done outcome=notification-failed code=E_DEADLINE"
		for _, record := range backgroundAlerts(t, s.home, want) {
			hung := "level=error cmd=alert agent=claude-code event=done outcome=sound-failed code=E_DEADLINE"
			if runtime.GOOS == "windows" && !slices.Contains(played(s, "claude-code", "done"), record) || runtime.GOOS != "windows" && record != hung && record != stopped {
				t.Errorf("a background alert logged %q", record)
			}
		}
	})
}

// alive watches the heartbeats of a hanging fake player and of its child for up to wait, and
// reports which of them moved: a process that is running moves its counter every 20 ms.
func alive(dir string, wait time.Duration) (player, child bool) {
	return beating(dir, "player", wait)
}

// beating is alive for the hanging fake program that writes the heartbeat file who (a player, or
// a notifier) and for the child that the last of them started.
func beating(dir, who string, wait time.Duration) (program, child bool) {
	var first [2]string
	var moved [2]bool
	for end := time.Now().Add(wait); time.Now().Before(end) && (!moved[0] || !moved[1]); time.Sleep(5 * time.Millisecond) {
		for i, name := range []string{who, "child"} {
			b, _ := os.ReadFile(filepath.Join(dir, name))
			switch beat := strings.TrimSpace(string(b)); {
			case beat == "": // not written yet, or being rewritten
			case first[i] == "":
				first[i] = beat
			case beat != first[i]:
				moved[i] = true
			}
		}
	}
	return moved[0], moved[1]
}

func TestBackgroundAlertEnds(t *testing.T) {
	// On Windows the player and the notifier are the OS's own; internal/alert covers _alert
	// there, with fake ones.
	const hung = "level=error cmd=alert agent=claude-code event=done outcome=sound-failed code=E_DEADLINE"
	left := func(t *testing.T, beats string) {
		t.Helper()
		time.Sleep(500 * time.Millisecond)
		if player, child := alive(beats, 300*time.Millisecond); player || child {
			t.Errorf("500 ms after _alert exited, the player runs: %v, its child: %v; want neither", player, child)
		}
	}

	t.Run("SPEC-Alert-001-AC-24 _alert ends in time and leaves no process behind", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("needs fake players and notifiers: Linux and macOS")
		}
		s, _ := withNotifications(t, withPlayers(t, "pw-play", "afplay"))
		// The player and the notifier both hang, and each has a child. Their heartbeats are kept
		// apart: both children write a file called child.
		beats, shows := t.TempDir(), t.TempDir()
		s.environ = with(s.environ, map[string]string{"FAKE_PLAYER_HANGS": beats, "FAKE_NOTIFIER_HANGS": shows})

		r, took := hook(t, s, nil, "_alert", "--agent", "claude-code", "--event", "done")

		r.silent(t, "_alert")
		if took > 5500*time.Millisecond {
			t.Errorf("_alert took %v; want at most 5.5 s", took)
		}
		left(t, beats)
		if notifier, child := beating(shows, "notifier", 300*time.Millisecond); notifier || child {
			t.Errorf("after _alert exited, the notifier runs: %v, its child: %v; want neither", notifier, child)
		}
		want := []string{
			"level=error cmd=alert agent=claude-code event=done outcome=notification-failed code=E_DEADLINE",
			hung,
		}
		got := records(s.home, "alert")
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("the log has %q; want %q", got, want)
		}
		if played, shown := s.played(t), s.shown(t); len(played) != 1 || len(shown) != 1 {
			t.Errorf("the players ran as %q and the notifiers as %q; want one run each", played, shown)
		}
	})

	// The built-in Sounds are short, so the player's own limit (the Sound's length + 2 s) ends a
	// hanging player before _alert's deadline does. A Sound of the user's own can be longer.
	t.Run("SPEC-Alert-001-AC-24 a Sound longer than the deadline is stopped at 5 s", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("needs fake players: Linux and macOS")
		}
		s := withPlayers(t, "pw-play", "afplay")
		beats := t.TempDir()
		long := wavFile(t, t.TempDir(), "long.wav", 30*time.Second)
		config := filepath.Join(s.home, "config.json")
		quoted, err := json.Marshal(long)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, config, `{"sound": {"default": `+string(quoted)+`}}`)
		// The fake player "plays" for as long as the clip lasts: it hangs for 30 s.
		s.environ = with(s.environ, map[string]string{"FAKE_PLAYER_HANGS": beats, configVar: config})

		r, took := hook(t, s, nil, "_alert", "--agent", "claude-code", "--event", "done")

		r.silent(t, "_alert")
		if took < 4500*time.Millisecond || took > 5500*time.Millisecond {
			t.Errorf("_alert took %v; want it to stop the Sound at its deadline of 5 s", took)
		}
		left(t, beats)
		if got := records(s.home, "alert"); !slices.Equal(got, []string{hung}) {
			t.Errorf("the log has %q; want %q", got, hung)
		}
		if got := s.played(t); !slices.Equal(got, []string{s.player + " " + long}) {
			t.Errorf("the players ran as %q; want one run with %q", got, long)
		}
	})

	// INV-03 also holds when the OS ends _alert early (a logout, a shutdown).
	t.Run("SPEC-Alert-001-AC-24 _alert that is told to end takes its player along", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("needs fake players and signals: Linux and macOS")
		}
		for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
			s := withPlayers(t, "pw-play", "afplay")
			beats := t.TempDir()
			s.environ = with(s.environ, map[string]string{"FAKE_PLAYER_HANGS": beats})
			ctx, cancel := context.WithTimeout(t.Context(), runTimeout)
			t.Cleanup(cancel)
			cmd := exec.CommandContext(ctx, agentbell, "_alert", "--agent", "claude-code", "--event", "done")
			cmd.Env = s.environ
			var output bytes.Buffer
			cmd.Stdout, cmd.Stderr = &output, &output
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			if player, child := alive(beats, 2*time.Second); !player || !child {
				t.Errorf("%v: the hanging player runs: %v, its child: %v; want both before the signal", sig, player, child)
			}

			told := time.Now()
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			err := cmd.Wait()
			took := time.Since(told)

			if err != nil || output.Len() != 0 || took > time.Second {
				t.Errorf("%v: _alert ended with %v after %v, output %q; want exit 0 within 1 s and no output", sig, err, took, output.String())
			}
			left(t, beats)
			if got := records(s.home, "alert"); !slices.Equal(got, []string{hung}) {
				t.Errorf("%v: the log has %q; want %q", sig, got, hung)
			}
		}
	})
}

func TestNotifyTerminalBell(t *testing.T) {
	// With notifications on, the bell rings and _alert shows the notification alone:
	// internal/alert/alert_test.go.
	t.Run("SPEC-Alert-001-AC-25 with no usable player notify rings the terminal bell", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("needs a pseudo-terminal made by the test: Linux")
		}
		skipInWSL(t)
		for _, tc := range []struct {
			name     string
			terminal bool
			shown    string // what the terminal receives
			outcome  string
		}{
			{"inside a terminal", true, "\a", "bell"},
			{"with no controlling terminal", false, "", "silent"},
		} {
			s := withPlayers(t) // none

			r, shown := runInSession(t, s.environ, tc.terminal, "notify", "--agent", "claude-code")

			r.silent(t, tc.name)
			if string(shown) != tc.shown {
				t.Errorf("%s: the terminal received %q; want %q", tc.name, shown, tc.shown)
			}
			want := []string{"level=error cmd=notify agent=claude-code event=done outcome=" + tc.outcome + " code=E_NO_PLAYER"}
			if got := records(s.home, "notify"); !slices.Equal(got, want) {
				t.Errorf("%s: the log has %q; want %q", tc.name, got, want)
			}
			time.Sleep(300 * time.Millisecond) // long enough for a background alert to show up
			if got := records(s.home, "alert"); len(got) != 0 {
				t.Errorf("%s: a background process ran (%q); want none", tc.name, got)
			}
		}
	})
}

// The ways an Agent on Windows runs a Hook's command line (hookCommand).
var hookShells = []string{"argv", "cmd /C", "PowerShell 5.1", "pwsh", "Git Bash"}

func TestNotifyFromWindowsShells(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-40 the hook command runs from every Windows shell, in a folder with a space and an accent", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("Windows shells")
		}
		home := filepath.Join(t.TempDir(), "José Núñez")
		bin := filepath.Join(home, "bin", "agentbell.exe")
		program, err := os.ReadFile(agentbell)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bin, program, 0o755); err != nil {
			t.Fatal(err)
		}
		config := filepath.Join(home, "config.json")
		writeFile(t, config, `{`+noCooldown+`}`)
		environ := with(isolatedEnv(home), map[string]string{configVar: config})

		runs := 0
		for _, shell := range hookShells {
			if _, found := hookCommand(t.Context(), shell, bin, "notify", "--agent", "claude-code"); !found {
				if os.Getenv("CI") != "" {
					t.Errorf("%s is not on this machine; CI must have it", shell)
				} else {
					t.Logf("%s is not on this machine: not checked", shell)
				}
				continue
			}
			r, _ := hookWith(t, environ, func(stdin io.WriteCloser) {
				_, _ = io.WriteString(stdin, `{"hook_event_name":"Stop"}`)
				_ = stdin.Close()
			}, func(ctx context.Context) *exec.Cmd {
				cmd, _ := hookCommand(ctx, shell, bin, "notify", "--agent", "claude-code")
				return cmd
			})
			runs++
			r.silent(t, shell)
			want := slices.Repeat([]string{"level=info cmd=notify agent=claude-code event=done outcome=handed-off code="}, runs)
			if got := records(home, "notify"); !slices.Equal(got, want) {
				t.Errorf("after %s: the log has %q; want %d handed-off records", shell, got, runs)
			}
		}
		// The background alerts work from that folder too, and are over before it is removed.
		for _, record := range backgroundAlerts(t, home, runs) {
			if !slices.Contains(played(playerSetup{player: "PlaySound"}, "claude-code", "done"), record) {
				t.Errorf("a background alert logged %q", record)
			}
		}
	})
}

func TestNotifyKeepsThePayloadPrivate(t *testing.T) {
	// The Message in the Desktop notification, the one place the marker may show, comes with the
	// first Integration: until then no Agent's payload has a Message. internal/alert/alert_test.go
	// follows a Message from Dispatch to the notifier.
	t.Run("SPEC-Alert-001-AC-41 nothing of the Agent's payload is kept on disk", func(t *testing.T) {
		const marker = "SECRET-PAYLOAD-123"
		// The working folder is absolute, so the Origin's project is the marker itself.
		cwd, _ := json.Marshal(filepath.Join(t.TempDir(), marker))
		payload := `{"hook_event_name":"Notification","prompt":"` + marker + ` do it","transcript_path":"/home/u/` + marker + `.jsonl","cwd":` + string(cwd) + `,"message":"` + marker + ` needs you"}`
		// Notifications on where the notifier is a fake one (Linux, macOS): the marker reaches it.
		s := withPlayers(t, "pw-play", "afplay")
		notifications := runtime.GOOS != "windows"
		if notifications {
			s = configured(t, s, `{`+noCooldown+`, "desktopNotification": {"enabled": true}}`)
		} else {
			s = configured(t, s, `{`+noCooldown+`}`)
		}
		s.environ = with(s.environ, map[string]string{"TERM_PROGRAM": "vscode"})
		send := func(text string) func(io.WriteCloser) {
			return func(stdin io.WriteCloser) {
				_, _ = io.WriteString(stdin, text)
				_ = stdin.Close()
			}
		}

		for name, run := range map[string]func() (result, time.Duration){
			"on stdin": func() (result, time.Duration) {
				return hook(t, s, send(payload), "notify", "--agent", "claude-code", "--event", "waiting")
			},
			"as the last argument": func() (result, time.Duration) {
				return hook(t, s, nil, "notify", "--agent", "claude-code", "--event", "waiting", payload)
			},
			"cut off on stdin": func() (result, time.Duration) {
				return hook(t, s, send(payload[:len(payload)-20]), "notify", "--agent", "claude-code", "--event", "waiting")
			},
			"as a stray argument": func() (result, time.Duration) { return hook(t, s, nil, "notify", "--agent", "claude-code", marker) },
		} {
			r, _ := run()
			r.silent(t, name)
		}
		if got := records(s.home, "notify"); len(got) != 4 {
			t.Errorf("the log has %d notify records (%q); want 4, one per call", len(got), got)
		}
		alerts := 4
		if notifications {
			alerts = 8 // the Sound and the notification of each
		}
		backgroundAlerts(t, s.home, alerts)
		if log, _ := os.ReadFile(logFile(s.home)); bytes.Contains(log, []byte("VS Code")) {
			t.Errorf("the log names the terminal app:\n%s", log)
		}
		if notifications {
			// The two calls whose payload was read show the marker, in the title (the project) and
			// the body (the message); the others show the folder agentbell runs in.
			got := strings.Join(s.shown(t), "\n")
			want := s.notifier + "\tClaude Code \u00b7 " + marker + " in VS Code: needs your input\t" + marker + " needs you"
			if n := strings.Count(got, want); n != 2 {
				t.Errorf("the fake notifier ran as\n%s\nwant %q twice", got, want)
			}
		}

		// The home folder holds everything AgentBell writes: the log, the state and cache folders.
		files := 0
		err := filepath.WalkDir(s.home, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			files++
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if filepath.Base(filepath.Dir(path)) == "sessions" {
				// The Session state keeps the project and the working folder for the Tray, and
				// nothing else of the payload (INV-05 since SPEC-Alert-001 0.10.0, Q12).
				b = withoutOrigin(t, b)
			}
			if strings.Contains(path, marker) || bytes.Contains(b, []byte(marker)) {
				t.Errorf("%s holds the payload's marker", path)
			}
			return nil
		})
		if err != nil || files == 0 {
			t.Errorf("looked through %d files of %s (error: %v); want at least the log", files, s.home, err)
		}
	})
}

func TestNotifyOrigin(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-47 the title names the folder agentbell runs in and the terminal app", func(t *testing.T) {
		s, notifications := withNotifications(t, withPlayers(t, "pw-play", "afplay"))
		if !notifications {
			t.Skip("Windows' notifier is part of the OS; internal/alert has the Origin with a fake notifier")
		}
		s = configured(t, s, `{`+noCooldown+`, "desktopNotification": {"enabled": true}}`)
		s.environ = with(s.environ, map[string]string{"TERM_PROGRAM": "vscode"})
		folder := filepath.Join(t.TempDir(), "Proj \u00c4")
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		in := func(args ...string) func(context.Context) *exec.Cmd {
			return func(ctx context.Context) *exec.Cmd {
				cmd := exec.CommandContext(ctx, agentbell, args...)
				cmd.Dir = folder
				return cmd
			}
		}

		r, _ := hookWith(t, s.environ, nil, in("notify")) // stdin: the null device
		r.silent(t, "notify")
		backgroundAlerts(t, s.home, 2)
		if r, _ := hookWith(t, s.environ, nil, in("test", "--no-sound")); r.code != 0 {
			t.Fatalf("test --no-sound: exit %d, stdout %q, stderr %q; want exit 0", r.code, r.stdout, r.stderr)
		}

		want := []string{
			s.notifier + "\tAgentBell \u00b7 Proj \u00c4 in VS Code: finished\tThe agent finished its turn.",
			s.notifier + "\tAgentBell \u00b7 Proj \u00c4 in VS Code: test\tIf you can read this, desktop notifications work.",
		}
		if got := s.shown(t); !slices.Equal(got, want) {
			t.Errorf("the fake notifier ran as %q; want %q", got, want)
		}
		if log, _ := os.ReadFile(logFile(s.home)); bytes.Contains(log, []byte("Proj")) {
			t.Errorf("the log names the project:\n%s", log)
		}
	})
}

func TestNotifyRunning(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-63 a running call costs at most 50 ms in the median of 10", func(t *testing.T) {
		s := withPlayers(t, "pw-play", "afplay")
		const runs = 10
		for range runs {
			r, _ := hook(t, s, func(stdin io.WriteCloser) {
				_, _ = io.WriteString(stdin, `{"session_id":"s1","hook_event_name":"PreToolUse","cwd":"/w/api"}`)
				_ = stdin.Close()
			}, "notify", "--agent", "claude-code", "--event", "running")
			r.silent(t, "notify --event running")
		}
		b, err := os.ReadFile(logFile(s.home))
		if err != nil {
			t.Fatal(err)
		}
		var took []int
		for _, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
			if !strings.Contains(line, " cmd=notify ") {
				continue
			}
			if !strings.Contains(line, " event=running outcome=recorded ") {
				t.Errorf("record %q; want event=running outcome=recorded", line)
			}
			_, ms, _ := strings.Cut(line, " duration_ms=")
			n, err := strconv.Atoi(strings.Fields(ms)[0])
			if err != nil {
				t.Fatalf("record %q has no duration_ms", line)
			}
			took = append(took, n)
		}
		if len(took) != runs {
			t.Fatalf("%d notify records; want %d", len(took), runs)
		}
		slices.Sort(took)
		median := (took[runs/2-1] + took[runs/2]) / 2
		t.Logf("notify --event running, %d runs: median %d ms, slowest %d ms", runs, median, took[runs-1])
		if median > 50 {
			t.Errorf("the median duration_ms is %d; want at most 50", median)
		}
	})
}

// withoutOrigin is a Session file without its project and folder, the two fields that may hold
// the Agent's working folder.
func withoutOrigin(t *testing.T, b []byte) []byte {
	t.Helper()
	var session map[string]any
	if err := json.Unmarshal(b, &session); err != nil {
		t.Fatalf("a Session file doesn't parse: %v", err)
	}
	delete(session, "project")
	delete(session, "folder")
	out, _ := json.Marshal(session)
	return out
}

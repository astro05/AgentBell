// SPDX-License-Identifier: MIT

package alert_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
)

// cooldownKey is the name under which the Cooldown keeps an Agent's session (§3.1 "Cooldown key").
func cooldownKey(agent, session string) string {
	sum := sha256.Sum256([]byte(agent + "\x00" + session))
	return hex.EncodeToString(sum[:])[:16]
}

// cooldownDir is where the machine whose state is in state keeps the Cooldown's files.
func cooldownDir(state string) string { return filepath.Join(state, "agentbell", "cooldown") }

// cooldownFiles lists the names in the Cooldown's folder; nil when there is no folder.
func cooldownFiles(t *testing.T, state string) []string {
	t.Helper()
	entries, err := os.ReadDir(cooldownDir(state))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func done(agent, session string) alert.Request {
	return alert.Request{Agent: agent, Session: session, Event: alert.EventDone}
}

func TestCooldown(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-11 one Alert per Agent and session within the Cooldown, by the clock in use", func(t *testing.T) {
		// The key of Agent a, session s1, worked out apart from this code: the first 16 hex digits
		// of the SHA-256 of "a", a zero byte and "s1".
		if got, want := cooldownKey("a", "s1"), "349c3a8dee6035b4"; got != want {
			t.Fatalf("this test's cooldownKey gives %q for a, s1; want %q", got, want)
		}
		state := t.TempDir()
		start := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
		at := func(after time.Duration, config string, r alert.Request) (alert.Outcome, ran) {
			t.Helper()
			m := machine{state: state, config: config, bell: true, now: func() time.Time { return start.Add(after) }}
			return m.dispatch(t, r)
		}
		const three = "" // the default: 3 s

		for _, step := range []struct {
			after   time.Duration
			request alert.Request
			want    alert.Outcome
		}{
			{0, done("a", "s1"), alert.OutcomeHandedOff},
			{100 * time.Millisecond, done("a", "s2"), alert.OutcomeHandedOff}, // another session: a key of its own
			{time.Second, done("a", "s1"), alert.OutcomeSkippedCooldown},
			{2999 * time.Millisecond, done("a", "s1"), alert.OutcomeSkippedCooldown},
			// 4 s after the Alert that was given: the skipped ones don't push the Cooldown on.
			{4 * time.Second, done("a", "s1"), alert.OutcomeHandedOff},
			// Another Event of the same session is the same key.
			{5 * time.Second, alert.Request{Agent: "a", Session: "s1", Event: alert.EventWaiting}, alert.OutcomeSkippedCooldown},
			// A clock that was set back: the last Alert is in the future, and that holds nothing up.
			{-time.Hour, done("a", "s1"), alert.OutcomeHandedOff},
		} {
			outcome, got := at(step.after, three, step.request)
			if outcome != step.want {
				t.Errorf("at %v, %+v: Dispatch returned %q; want %q", step.after, step.request, outcome, step.want)
			}
			wantStarted := 0
			if step.want == alert.OutcomeHandedOff {
				wantStarted = 1
			}
			if len(got.started) != wantStarted || got.bells != 0 {
				t.Errorf("at %v: %d processes started, %d rings; want %d and none", step.after, len(got.started), got.bells, wantStarted)
			}
			wantRecord := "level=info cmd=notify agent=a event=" + string(step.request.Event) + " outcome=" + string(step.want) + " code="
			if len(got.log) == 0 || got.log[len(got.log)-1] != wantRecord {
				t.Errorf("at %v: the log ends with %q; want %q", step.after, got.log, wantRecord)
			}
		}
		// What is left: the time of each key's last Alert, and no lock.
		want := []string{cooldownKey("a", "s1") + ".last", cooldownKey("a", "s2") + ".last"}
		slices.Sort(want)
		if got := cooldownFiles(t, state); !slices.Equal(got, want) {
			t.Errorf("the Cooldown's folder holds %q; want %q", got, want)
		}
		// The time is the clock's, in milliseconds: here the one of the last step.
		last, err := os.ReadFile(filepath.Join(cooldownDir(state), cooldownKey("a", "s1")+".last"))
		if wantLast := strconv.FormatInt(start.Add(-time.Hour).UnixMilli(), 10); err != nil || string(last) != wantLast {
			t.Errorf("the file of a, s1 holds %q (%v); want %q", last, err, wantLast)
		}

		// Cooldown 0: every call alerts, and nothing is kept.
		for i := range 3 {
			if outcome, _ := at(0, `{"cooldownSeconds": 0}`, done("b", "s1")); outcome != alert.OutcomeHandedOff {
				t.Errorf("Cooldown 0, call %d: Dispatch returned %q; want handed-off", i+1, outcome)
			}
		}
		if got := cooldownFiles(t, state); !slices.Equal(got, want) {
			t.Errorf("after Cooldown 0 the folder holds %q; want no file for Agent b: %q", got, want)
		}

		// A skipped Alert rings no bell either, when there is no player.
		// (The last Alert of a, s1 was given an hour before the start, by the clock that was set back.)
		m := machine{state: state, noPlayer: true, bell: true, now: func() time.Time { return start.Add(-time.Hour + time.Second) }}
		if outcome, got := m.dispatch(t, done("a", "s1")); outcome != alert.OutcomeSkippedCooldown || got.bells != 0 {
			t.Errorf("no player, inside the Cooldown: Dispatch returned %q, %d rings; want skipped-cooldown and no ring", outcome, got.bells)
		}
	})

	t.Run("SPEC-Alert-001-AC-11 the settings come before the Cooldown, and what they skip is not counted", func(t *testing.T) {
		state := t.TempDir()
		for config, want := range map[string]alert.Outcome{
			`{"agents": {"a": {"muted": true}}}`: alert.OutcomeSkippedMuted,
			`{"events": {"done": false}}`:        alert.OutcomeSkippedEventOff,
			`{"sound": {"enabled": false}}`:      alert.OutcomeSkippedDisabled,
		} {
			if outcome, _ := (machine{state: state, config: config}).dispatch(t, done("a", "s1")); outcome != want {
				t.Fatalf("%s: Dispatch returned %q; want %q", config, outcome, want)
			}
			if got := cooldownFiles(t, state); len(got) != 0 {
				t.Errorf("%s: the Cooldown's folder holds %q; want nothing", config, got)
			}
		}
		if outcome, _ := (machine{state: state}).dispatch(t, done("a", "s1")); outcome != alert.OutcomeHandedOff {
			t.Errorf("unmuted right after: Dispatch returned %q; want handed-off", outcome)
		}
	})

	t.Run("SPEC-Alert-001-AC-11 files that nothing has touched for a day are cleared away, 50 at a time", func(t *testing.T) {
		state := t.TempDir()
		dir := cooldownDir(state)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-25 * time.Hour)
		for i := range 60 {
			file := filepath.Join(dir, "old"+strconv.Itoa(i)+".last")
			if err := os.WriteFile(file, []byte("1"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(file, old, old); err != nil {
				t.Fatal(err)
			}
		}
		recent := filepath.Join(dir, "recent.last")
		if err := os.WriteFile(recent, []byte("1"), 0o600); err != nil {
			t.Fatal(err)
		}

		for call, wantOld := range []int{10, 0} {
			agent := "a" + strconv.Itoa(call)
			if outcome, _ := (machine{state: state}).dispatch(t, done(agent, "")); outcome != alert.OutcomeHandedOff {
				t.Fatalf("call %d: Dispatch returned %q; want handed-off", call+1, outcome)
			}
			olds := 0
			for _, name := range cooldownFiles(t, state) {
				if strings.HasPrefix(name, "old") {
					olds++
				}
			}
			if olds != wantOld {
				t.Errorf("after call %d, %d of the 60 old files are left; want %d", call+1, olds, wantOld)
			}
		}
		if _, err := os.Stat(recent); err != nil {
			t.Errorf("a file of an hour ago was cleared away: %v", err)
		}
	})

	t.Run("SPEC-Alert-001-AC-12 of eight calls at the same moment, one alerts", func(t *testing.T) {
		state, meet := t.TempDir(), t.TempDir()
		// The helpers' config: see dispatchOnce.
		if err := os.WriteFile(filepath.Join(state, "config.json"), []byte(`{"cooldownSeconds": 60}`), 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), helperWait)
		defer cancel()
		const calls = 8
		outcomes := make([]string, calls)
		var all sync.WaitGroup
		for i := range calls {
			all.Go(func() {
				cmd := exec.CommandContext(ctx, os.Args[0])
				cmd.Env = append(os.Environ(), helperVar+"=dispatch", stateVar+"="+state, meetVar+"="+meet)
				out, err := cmd.Output()
				if err != nil {
					t.Errorf("helper %d: %v", i, err)
				}
				outcomes[i] = strings.TrimSpace(string(out))
			})
		}
		// The moment is set once all eight run, however long they took to start.
		for ready := 0; ready < calls; time.Sleep(5 * time.Millisecond) {
			if ctx.Err() != nil {
				t.Fatalf("%d of %d helpers got ready in %v", ready, calls, helperWait)
			}
			entries, err := os.ReadDir(meet)
			if err != nil {
				t.Fatal(err)
			}
			ready = len(entries)
		}
		at := strconv.FormatInt(time.Now().Add(200*time.Millisecond).UnixNano(), 10)
		whole := filepath.Join(meet, goFile+".new")
		if err := os.WriteFile(whole, []byte(at), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(whole, filepath.Join(meet, goFile)); err != nil {
			t.Fatal(err)
		}
		all.Wait()

		handedOff := 0
		for _, outcome := range outcomes {
			switch alert.Outcome(outcome) {
			case alert.OutcomeHandedOff:
				handedOff++
			case alert.OutcomeSkippedDuplicate, alert.OutcomeSkippedCooldown:
			default:
				t.Errorf("a call ended as %q; want handed-off, skipped-duplicate or skipped-cooldown", outcome)
			}
		}
		if handedOff != 1 {
			t.Errorf("%d of %d calls alerted (%q); want exactly one", handedOff, calls, outcomes)
		}
	})

	t.Run("SPEC-Alert-001-AC-13 a lock left behind is cleared away, and a fresh one means a twin call", func(t *testing.T) {
		state := t.TempDir()
		dir := cooldownDir(state)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		lock := func(agent string, age time.Duration) string {
			t.Helper()
			file := filepath.Join(dir, cooldownKey(agent, "s1")+".lock")
			if err := os.WriteFile(file, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(file, time.Now().Add(-age), time.Now().Add(-age)); err != nil {
				t.Fatal(err)
			}
			return file
		}
		// The twin's lock first, taken this instant: it must still count as held when Dispatch looks.
		twin := lock("twin", 0)
		outcome, got := machine{state: state}.dispatch(t, done("twin", "s1"))
		if outcome != alert.OutcomeSkippedDuplicate || len(got.started) != 0 {
			t.Errorf("a lock of this instant: Dispatch returned %q, %d processes started; want skipped-duplicate and none", outcome, len(got.started))
		}
		if want := "level=info cmd=notify agent=twin event=done outcome=skipped-duplicate code="; len(got.log) == 0 || got.log[len(got.log)-1] != want {
			t.Errorf("a lock of this instant: the log ends with %q; want %q", got.log, want)
		}
		if _, err := os.Stat(twin); err != nil {
			t.Errorf("the twin call's lock was removed: %v; want it left to the call that holds it", err)
		}

		left := lock("left", 10*time.Second)
		outcome, got = machine{state: state}.dispatch(t, done("left", "s1"))
		if outcome != alert.OutcomeHandedOff || len(got.started) != 1 {
			t.Errorf("a lock of 10 s ago: Dispatch returned %q, %d processes started; want handed-off and one", outcome, len(got.started))
		}
		if _, err := os.Stat(left); err == nil {
			t.Error("the lock of 10 s ago is still there; want it removed")
		}

		// A lock dated an hour from now was left behind before the clock was set back.
		ahead := lock("ahead", -time.Hour)
		if outcome, _ := (machine{state: state}).dispatch(t, done("ahead", "s1")); outcome != alert.OutcomeHandedOff {
			t.Errorf("a lock dated in the future: Dispatch returned %q; want handed-off", outcome)
		}
		if _, err := os.Stat(ahead); err == nil {
			t.Error("the lock dated in the future is still there; want it removed")
		}
		// Nothing is left but the times of the two Alerts that were given, and the twin's lock.
		want := []string{cooldownKey("ahead", "s1") + ".last", cooldownKey("left", "s1") + ".last", cooldownKey("twin", "s1") + ".lock"}
		slices.Sort(want)
		if got := cooldownFiles(t, state); !slices.Equal(got, want) {
			t.Errorf("the Cooldown's folder holds %q; want %q", got, want)
		}
	})

	t.Run("SPEC-Alert-001-AC-14 a state folder that can't be used doesn't cost the Alert", func(t *testing.T) {
		// A file where the folders of AgentBell's state would be.
		inTheWay := filepath.Join(t.TempDir(), "state")
		if err := os.WriteFile(inTheWay, []byte("in the way"), 0o600); err != nil {
			t.Fatal(err)
		}
		for call := 1; call <= 2; call++ { // nothing could be kept, so the second call alerts too
			outcome, got := machine{state: inTheWay}.dispatch(t, done("a", "s1"))
			if outcome != alert.OutcomeHandedOff || got.exit != 0 || len(got.started) != 1 {
				t.Errorf("call %d: Dispatch returned %q, exit %d, %d processes started; want handed-off, 0 and one", call, outcome, got.exit, len(got.started))
			}
		}

		// The state folder is fine, and a file is where the Cooldown's folder would be.
		state := t.TempDir()
		if err := os.MkdirAll(filepath.Dir(cooldownDir(state)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cooldownDir(state), []byte("in the way"), 0o600); err != nil {
			t.Fatal(err)
		}
		outcome, got := machine{state: state}.dispatch(t, done("a", "s1"))
		if want := []string{"level=info cmd=notify agent=a event=done outcome=handed-off code="}; outcome != alert.OutcomeHandedOff || !slices.Equal(got.log, want) {
			t.Errorf("a file in the Cooldown folder's place: Dispatch returned %q, log %q; want handed-off and %q", outcome, got.log, want)
		}
	})

	t.Run("SPEC-Alert-001-AC-14 an Alert whose background process can't start is on the Cooldown's record all the same", func(t *testing.T) {
		state := t.TempDir()
		if outcome, _ := (machine{state: state, startFails: true}).dispatch(t, done("a", "s1")); outcome != alert.OutcomeFailed {
			t.Fatalf("a start that fails: Dispatch returned %q; want failed", outcome)
		}
		if got, want := cooldownFiles(t, state), []string{cooldownKey("a", "s1") + ".last"}; !slices.Equal(got, want) {
			t.Errorf("after the failed start the Cooldown's folder holds %q; want %q", got, want)
		}
		if outcome, _ := (machine{state: state}).dispatch(t, done("a", "s1")); outcome != alert.OutcomeSkippedCooldown {
			t.Errorf("right after the failed start: Dispatch returned %q; want skipped-cooldown", outcome)
		}
	})
}

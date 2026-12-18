// SPDX-License-Identifier: MIT

package e2e

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The test binary also plays the command the Wrapper runs.
const (
	// helperEcho copies stdin to stdout, writes its arguments to stderr, and exits with the code
	// its first argument gives.
	helperEcho = "e2e-run-echo"
	// helperWait writes <dir>/started and waits for Ctrl+C; then writes <dir>/interrupted, takes a
	// moment, writes <dir>/ending, and ends as Ctrl+C ends a program.
	helperWait = "e2e-run-wait"
	// helperTimed prints "pid=<its pid> at=<UnixNano>", sleeps the milliseconds of its second
	// argument, prints "end=<UnixNano>", and exits with the code its first argument gives.
	helperTimed = "e2e-run-timed"
)

// runHelper plays the helper args name, if they name one; it never returns then.
func runHelper(args []string) {
	if len(args) < 2 {
		return
	}
	switch args[0] {
	case helperEcho:
		_, _ = io.Copy(os.Stdout, os.Stdin)
		fmt.Fprintf(os.Stderr, "args: %q\n", args[1:])
		code, _ := strconv.Atoi(args[1])
		os.Exit(code)
	case helperTimed:
		fmt.Printf("pid=%d at=%d\n", os.Getpid(), time.Now().UnixNano())
		if len(args) > 2 {
			ms, _ := strconv.Atoi(args[2])
			time.Sleep(time.Duration(ms) * time.Millisecond)
		}
		fmt.Printf("end=%d\n", time.Now().UnixNano())
		code, _ := strconv.Atoi(args[1])
		os.Exit(code)
	case helperWait:
		dir := args[1]
		interrupt := make(chan os.Signal, 1)
		signal.Notify(interrupt, os.Interrupt)
		mark := func(name string) { _ = os.WriteFile(filepath.Join(dir, name), nil, 0o600) }
		mark("started")
		select {
		case <-interrupt:
		case <-time.After(runTimeout):
			os.Exit(1)
		}
		mark("interrupted")
		time.Sleep(300 * time.Millisecond)
		mark("ending")
		endByInterrupt()
	}
}

// helper is the command line that runs this test binary as the helper mode with args.
func helper(t *testing.T, mode string, args ...string) []string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return append([]string{self, mode}, args...)
}

// wrapped runs the test build in dir with args, stdin given, and returns its result and pid.
func wrapped(t *testing.T, m machine, dir string, stdin []byte, args ...string) (result, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, fakebell(t), args...)
	cmd.Env, cmd.Dir = m.environ, dir
	cmd.Stdin = bytes.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	code := 0
	if err := cmd.Wait(); err != nil {
		var exit *exec.ExitError
		if ctx.Err() != nil || !errors.As(err, &exit) {
			t.Fatalf("agentbell %s: %v", strings.Join(args, " "), errors.Join(err, ctx.Err()))
		}
		code = exit.ExitCode()
	}
	return result{stdout.String(), stderr.String(), code}, cmd.Process.Pid
}

// dispatched is the end Alerts the test build's Dispatch recorded: every call but running.
func dispatched(m machine) []string {
	return slices.DeleteFunc(allDispatched(m), func(line string) bool { return strings.Contains(line, " event=running ") })
}

// allDispatched is every call the test build's Dispatch recorded.
func allDispatched(m machine) []string {
	b, _ := os.ReadFile(m.record)
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.HasPrefix(line, "Dispatch ") {
			out = append(out, line)
		}
	}
	return out
}

// timed reads what helperTimed printed: its pid, when it started, and when it ended.
func timed(t *testing.T, stdout string) (pid int, at, end time.Time) {
	t.Helper()
	var atNs, endNs int64
	if _, err := fmt.Sscanf(stdout, "pid=%d at=%d\nend=%d\n", &pid, &atNs, &endNs); err != nil {
		t.Fatalf("the helper printed %q: %v", stdout, err)
	}
	return pid, time.Unix(0, atNs), time.Unix(0, endNs)
}

// withEnv is m with more environment variables.
func withEnv(m machine, kv ...string) machine {
	m.environ = append(slices.Clone(m.environ), kv...)
	return m
}

// selfAgent is the Agent the Wrapper names for this test binary.
func selfAgent(t *testing.T) string {
	t.Helper()
	self, _ := os.Executable()
	name := strings.ToLower(filepath.Base(self))
	if runtime.GOOS == "windows" {
		name = strings.TrimSuffix(name, ".exe")
	}
	return strings.NewReplacer(".", "-", "_", "-").Replace(name)
}

func TestRun(t *testing.T) {
	input := []byte("line one\r\nline two\x00 with a zero byte\n")

	t.Run("SPEC-Setup-001-AC-51 the Wrapper sends running with its child as the Agent process, then the end", func(t *testing.T) {
		self, _ := os.Executable()
		for _, tc := range []struct {
			code, sleep string
			end         string
		}{{"0", "300", "done"}, {"3", "300", "error"}, {"0", "0", "done"}} {
			m := newMachine(t, nil)
			r, wrapper := wrapped(t, m, "", nil, append([]string{"run", "--"}, helper(t, helperTimed, tc.code, tc.sleep)...)...)
			child, at, _ := timed(t, r.stdout)
			want, _ := strconv.Atoi(tc.code)
			got := allDispatched(m)
			if r.code != want || len(got) != 2 {
				t.Fatalf("run -- helper %s %s: exit %d, Dispatch %q; want exit %d, running then %s", tc.code, tc.sleep, r.code, got, want, tc.end)
			}
			session := fmt.Sprintf("session=run-%d ", wrapper)
			prefix := "Dispatch agent=" + selfAgent(t) + " event=running " + session + `folder="" `
			var pid int
			var startMs int64
			var exe string
			if !strings.HasPrefix(got[0], prefix) {
				t.Errorf("the first Dispatch is %q; want it to start %q", got[0], prefix)
			} else if _, err := fmt.Sscanf(strings.TrimPrefix(got[0], prefix), "process=%d start=%d exe=%s", &pid, &startMs, &exe); err != nil {
				t.Errorf("the running Dispatch %q has no process: %v", got[0], err)
			} else {
				// A child that ended at once may have ended before the Wrapper read it: no start time.
				start := time.UnixMilli(startMs)
				if startMs == 0 && tc.sleep == "0" {
					start = at
				}
				if pid != child || !strings.EqualFold(exe, filepath.Base(self)) || start.After(at) || at.Sub(start) > 10*time.Second {
					t.Errorf("the running Dispatch names process %d started %v, %s; want the child %d, started before %v, %s", pid, start, exe, child, at, filepath.Base(self))
				}
			}
			if !strings.HasPrefix(got[1], "Dispatch agent="+selfAgent(t)+" event="+tc.end+" "+session) {
				t.Errorf("the second Dispatch is %q; want %s in the same session", got[1], tc.end)
			}
		}
	})

	t.Run("SPEC-Setup-001-AC-52 a running Dispatch that fails or hangs neither holds the child back nor the exit", func(t *testing.T) {
		argv := append([]string{"run", "--"}, helper(t, helperTimed, "0", "300")...)
		// The child's start after the Wrapper's, with Dispatch as it is: the least of three runs.
		delay := func(m machine) (least time.Duration, exitAfterEnd time.Duration, code int) {
			least = time.Hour
			for range 3 {
				before := time.Now()
				r, _ := wrapped(t, m, "", nil, argv...)
				exited := time.Now()
				_, at, end := timed(t, r.stdout)
				least = min(least, at.Sub(before))
				exitAfterEnd, code = exited.Sub(end), r.code
			}
			return least, exitAfterEnd, code
		}
		// The child is this test binary: built with -race, it sleeps 1 s after printing its end,
		// before it exits (GORACE atexit_sleep_ms), and the Wrapper rightly waits for its exit.
		m := withEnv(newMachine(t, nil), "GORACE=atexit_sleep_ms=0")
		base, _, _ := delay(m)
		for _, mode := range []string{"fail", "block"} {
			mm := withEnv(m, "E2EFAKE_RUNNING="+mode)
			got, exitAfterEnd, code := delay(mm)
			if code != 0 || got > base+50*time.Millisecond {
				t.Errorf("%s: exit %d; the child started %v after the Wrapper, %v with Dispatch as it is; want 0 and no more than 50 ms later", mode, code, got, base)
			}
			if mode == "block" && exitAfterEnd > 1200*time.Millisecond {
				t.Errorf("block: the Wrapper exited %v after its child's end; want at most 1.2 s", exitAfterEnd)
			}
		}
		log := readFile(t, logFile(m.home))
		for _, want := range []string{"failed", "still sending after 1s"} {
			if !strings.Contains(log, want) || !strings.Contains(log, "running") {
				t.Errorf("the log doesn't say %q of the running Dispatch:\n%s", want, log)
			}
		}
	})

	t.Run("SPEC-Setup-001-AC-37 the command's streams pass through; exit 0 is done, 3 is error", func(t *testing.T) {
		m := newMachine(t, nil)
		for _, code := range []string{"0", "3"} {
			argv := helper(t, helperEcho, code)
			direct := exec.Command(argv[0], argv[1:]...)
			direct.Stdin = bytes.NewReader(input)
			var wantOut, wantErr bytes.Buffer
			direct.Stdout, direct.Stderr = &wantOut, &wantErr
			_ = direct.Run()

			r, _ := wrapped(t, m, "", input, append([]string{"run", "--"}, argv...)...)
			want, _ := strconv.Atoi(code)
			if r.code != want || r.stdout != wantOut.String() || r.stderr != wantErr.String() {
				t.Errorf("run -- helper %s: exit %d, stdout %q, stderr %q; want exit %d and the helper's own %q, %q", code, r.code, r.stdout, r.stderr, want, wantOut.String(), wantErr.String())
			}
		}
		got := dispatched(m)
		if len(got) != 2 || !strings.Contains(got[0], " event=done ") || !strings.Contains(got[1], " event=error ") {
			t.Errorf("Dispatch got %q; want done, then error", got)
		}
	})

	t.Run("SPEC-Setup-001-AC-38 the Agent is the command's name, or --agent; the session is the Wrapper's", func(t *testing.T) {
		m := newMachine(t, nil)
		dir := t.TempDir()
		self, _ := os.Executable()
		program, err := os.ReadFile(self)
		if err != nil {
			t.Fatal(err)
		}
		name, command := "My_Tool", "."+string(filepath.Separator)+"My_Tool"
		if runtime.GOOS == "windows" {
			name = "My Tool.exe"
			command = filepath.Join(dir, name)
		}
		if err := os.WriteFile(filepath.Join(dir, name), program, 0o700); err != nil {
			t.Fatal(err)
		}
		r1, pid1 := wrapped(t, m, dir, nil, "run", "--", command, helperEcho, "0")
		r2, pid2 := wrapped(t, m, dir, nil, "run", "--agent", "codex", "--", self, helperEcho, "0")
		want := []string{
			fmt.Sprintf(`Dispatch agent=my-tool event=done session=run-%d folder=""`, pid1),
			fmt.Sprintf(`Dispatch agent=codex event=done session=run-%d folder=""`, pid2),
		}
		if got := dispatched(m); r1.code != 0 || r2.code != 0 || !slices.Equal(got, want) {
			t.Errorf("exits %d, %d (%s%s); Dispatch got %q; want %q", r1.code, r2.code, r1.stderr, r2.stderr, got, want)
		}
		if r := m.run(t, "run", "--agent", "Not An ID", "--", self, helperEcho, "0"); r.code != 2 || !strings.Contains(r.stderr, "E_USAGE") {
			t.Errorf("run --agent \"Not An ID\": exit %d, stderr %q; want E_USAGE, exit 2", r.code, r.stderr)
		}
	})

	t.Run("SPEC-Setup-001-AC-39 Ctrl+C ends the command, not the Wrapper; exit 130 and no Alert", func(t *testing.T) {
		m := newMachine(t, nil)
		marks := t.TempDir()
		code := interruptWrapped(t, m, marks, append([]string{"run", "--"}, helper(t, helperWait, marks)...)...)
		for _, mark := range []string{"started", "interrupted", "ending"} {
			if _, err := os.Stat(filepath.Join(marks, mark)); err != nil {
				t.Errorf("the helper never wrote %s: run ended before its command", mark)
			}
		}
		if got := dispatched(m); code != 130 || len(got) != 0 {
			t.Errorf("run after Ctrl+C: exit %d, Dispatch got %q; want 130 and none", code, got)
		}
	})

	t.Run("SPEC-Setup-001-AC-40 a command that can't start, no command, and no --", func(t *testing.T) {
		m := newMachine(t, nil)
		if r := m.run(t, "run", "--", "agentbell-does-not-exist"); r.code != 127 || !strings.Contains(r.stderr, "can't start agentbell-does-not-exist") || !strings.Contains(r.stderr, "(E_RUN_START)") || r.stdout != "" {
			t.Errorf("run -- does-not-exist: exit %d, stdout %q, stderr %q; want 127 and E_RUN_START", r.code, r.stdout, r.stderr)
		}
		for _, args := range [][]string{{"run", "--"}, {"run"}} {
			if r := m.run(t, args...); r.code != 2 || !strings.Contains(r.stderr, "(E_USAGE)") {
				t.Errorf("%q: exit %d, stderr %q; want 2 and E_USAGE", args, r.code, r.stderr)
			}
		}
		if got := dispatched(m); len(got) != 0 {
			t.Errorf("Dispatch got %q; want none", got)
		}
		// Without --, the command and everything after it, flags too, pass as they are.
		argv := helper(t, helperEcho, "0", "--verbose", "-x")
		r, _ := wrapped(t, m, "", nil, append([]string{"run"}, argv...)...)
		wantArgs := fmt.Sprintf("args: %q\n", []string{"0", "--verbose", "-x"})
		want := []string{"Dispatch agent=" + selfAgent(t) + " event=done session="}
		if got := dispatched(m); r.code != 0 || r.stderr != wantArgs || len(got) != 1 || !strings.HasPrefix(got[0], want[0]) {
			t.Errorf("run helper 0 --verbose -x: exit %d, stderr %q, Dispatch %q; want exit 0, %q, %q", r.code, r.stderr, got, wantArgs, want)
		}
	})
}

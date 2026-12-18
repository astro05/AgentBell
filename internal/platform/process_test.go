// SPDX-License-Identifier: MIT

package platform_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/platform"
)

// The test binary doubles as the child programs of the process tests: with helperVar set, it
// acts as that helper instead of running tests.
const (
	helperVar = "AGENTBELL_TEST_HELPER"
	beatsVar  = "AGENTBELL_TEST_BEATS" // the folder a helper writes its heartbeat file into
	fileVar   = "AGENTBELL_TEST_FILE"  // the file the "detached" helper writes
)

func TestMain(m *testing.M) {
	switch os.Getenv(helperVar) {
	case "":
		os.Exit(m.Run())
	case "tree": // starts a grandchild, then both live until killed
		grandchild := exec.Command(os.Args[0])
		grandchild.Env = append(os.Environ(), helperVar+"=leaf")
		if err := grandchild.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		beatForever("child")
	case "leaf":
		beatForever("grandchild")
	case "exit-3":
		os.Exit(3)
	case "detach-parent": // starts the "detached" helper, says how long that took, and is done
		started := time.Now()
		err := platform.StartDetached([]string{os.Args[0]}, append(os.Environ(), helperVar+"=detached"))
		fmt.Println(time.Since(started).Milliseconds(), err)
		// Closed here, not left to the exit: a test binary built with -race sleeps for 1 s
		// before it exits, and the test times how long this stream stays open.
		_ = os.Stdout.Close()
	case "proc-outer": // starts "proc-inner" and lives on (SPEC-001 AC-62)
		inner := exec.Command(os.Args[0])
		inner.Env = append(os.Environ(), helperVar+"=proc-inner")
		if err := inner.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		time.Sleep(30 * time.Second)
	case "proc-inner": // writes its pid into its file, then lives on
		_ = os.WriteFile(os.Getenv(fileVar), []byte(strconv.Itoa(os.Getpid())), 0o644)
		time.Sleep(30 * time.Second)
	case "detached": // outlives its parent: writes its file after 1 s
		time.Sleep(time.Second)
		_ = os.WriteFile(os.Getenv(fileVar), []byte("written"), 0o644)
	}
}

// beatForever rewrites <beats>/<name> with a growing counter every 20 ms: a sign of life a test
// can read without asking the OS about process IDs. "Forever" ends after 30 s, so a helper that a
// broken kill leaves behind doesn't stay on the machine.
func beatForever(name string) {
	for n := 1; n < 1500; n++ {
		_ = os.WriteFile(filepath.Join(os.Getenv(beatsVar), name), []byte(strconv.Itoa(n)), 0o644)
		time.Sleep(20 * time.Millisecond)
	}
}

// helper is the argv and environment that run this test binary as the helper called mode.
func helper(mode, beats string) (argv, environ []string) {
	return []string{os.Args[0]}, append(os.Environ(), helperVar+"="+mode, beatsVar+"="+beats)
}

// beat reads a helper's heartbeat counter; "" when it never wrote one.
func beat(beats, name string) string {
	b, _ := os.ReadFile(filepath.Join(beats, name))
	return string(b)
}

func TestRunBounded(t *testing.T) {
	t.Run("SPEC-001-AC-36 RunBounded kills the whole process tree at its deadline", func(t *testing.T) {
		beats := t.TempDir()
		argv, environ := helper("tree", beats)

		// The 300 ms deadline starts once the child and its grandchild are both alive, so a slow
		// machine can't pass by never starting the grandchild.
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var ended time.Time
		go func() {
			for beat(beats, "child") == "" || beat(beats, "grandchild") == "" {
				if ctx.Err() != nil {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			time.Sleep(300 * time.Millisecond)
			ended = time.Now()
			cancel()
		}()
		giveUp := time.AfterFunc(20*time.Second, cancel) // the helpers never came up
		defer giveUp.Stop()

		_, err := platform.RunBounded(ctx, argv, platform.RunOptions{Env: environ})
		returned := time.Now()

		var coded *platform.Error
		if !errors.As(err, &coded) || coded.Code != "E_DEADLINE" {
			t.Fatalf("got error %v; want one with E_DEADLINE", err)
		}
		if ended.IsZero() {
			t.Fatal("the child and grandchild never both started")
		}
		if took := returned.Sub(ended); took > 500*time.Millisecond {
			t.Errorf("returned %v after the deadline; want within 500 ms", took)
		}
		time.Sleep(500 * time.Millisecond)
		child, grandchild := beat(beats, "child"), beat(beats, "grandchild")
		time.Sleep(200 * time.Millisecond)
		if now := beat(beats, "child"); now != child {
			t.Errorf("the child is still alive 500 ms later (heartbeat %s → %s)", child, now)
		}
		if now := beat(beats, "grandchild"); now != grandchild {
			t.Errorf("the grandchild is still alive 500 ms later (heartbeat %s → %s)", grandchild, now)
		}

		_, err = platform.RunBounded(t.Context(), []string{filepath.Join(t.TempDir(), "no-such-program")}, platform.RunOptions{})
		if !errors.As(err, &coded) || coded.Code != "E_PROCESS_START" {
			t.Errorf("a missing program: got error %v; want one with E_PROCESS_START", err)
		}

		argv, environ = helper("exit-3", beats)
		code, err := platform.RunBounded(t.Context(), argv, platform.RunOptions{Env: environ})
		if code != 3 || err != nil {
			t.Errorf("a program that exits 3: got exit code %d, error %v; want 3 and no error", code, err)
		}
	})
}

func TestStartDetached(t *testing.T) {
	t.Run("SPEC-001-AC-35 StartDetached starts a process that outlives its parent and holds none of its streams", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "written")
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		parent := exec.CommandContext(ctx, os.Args[0])
		parent.Env = append(os.Environ(), helperVar+"=detach-parent", fileVar+"="+file)
		stdout, err := parent.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		started := time.Now()
		if err := parent.Start(); err != nil {
			t.Fatal(err)
		}
		// The pipe ends when no process holds its other end: the parent closes it once
		// StartDetached is back, so only a detached process that inherited it can keep it open.
		report, err := io.ReadAll(stdout)
		ended := time.Since(started)
		// Looked at now, not after the parent is gone: how long the parent takes to exit says
		// nothing here (with -race it is a second, and the file is rightly there by then).
		_, statErr := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := parent.Wait(); err != nil {
			t.Fatalf("the parent process failed: %v", err)
		}

		if ended > time.Second {
			t.Errorf("the parent's stdout stayed open for %v; want it closed within 1 s, so the detached process doesn't hold it", ended)
		}
		var ms int64
		var result string
		if _, err := fmt.Sscan(string(report), &ms, &result); err != nil || result != "<nil>" || ms > 100 {
			t.Errorf("the parent reported %q; want StartDetached back within 100 ms with no error", report)
		}
		if statErr == nil {
			t.Error("the detached process's file existed when the parent's stdout closed; want it written afterwards")
		}
		for range 250 { // at most 5 s
			if _, err := os.Stat(file); err == nil {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Error("the detached process never wrote its file: it did not outlive its parent")
	})

	t.Run("SPEC-001-AC-35 a program that can't be started is E_PROCESS_START", func(t *testing.T) {
		var coded *platform.Error
		err := platform.StartDetached([]string{filepath.Join(t.TempDir(), "no-such-program")}, nil)
		if !errors.As(err, &coded) || coded.Code != "E_PROCESS_START" {
			t.Errorf("got %v; want an error with E_PROCESS_START", err)
		}
	})
}

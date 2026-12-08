// SPDX-License-Identifier: MIT

package platform_test

import (
	"context"
	"errors"
	"fmt"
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

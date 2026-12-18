// SPDX-License-Identifier: MIT

package platform_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/platform"
)

// sameExe reports whether Proc.Exe names the executable at path: on Linux the command name may
// be cut to 15 characters when the executable can't be read.
func sameExe(got, path string) bool {
	want := filepath.Base(path)
	return got == want || (len(got) == 15 && strings.HasPrefix(want, got))
}

func TestAncestors(t *testing.T) {
	t.Run("SPEC-001-AC-62 Ancestors and Alive name processes by pid and start time", func(t *testing.T) {
		pidFile := filepath.Join(t.TempDir(), "inner.pid")
		outer := exec.Command(os.Args[0])
		outer.Env = append(os.Environ(), helperVar+"=proc-outer", fileVar+"="+pidFile)
		if err := outer.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = outer.Process.Kill(); _ = outer.Wait() })

		var innerPID int
		for deadline := time.Now().Add(10 * time.Second); innerPID == 0; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal("the inner helper never wrote its pid")
			}
			b, _ := os.ReadFile(pidFile)
			innerPID, _ = strconv.Atoi(string(b))
		}
		t.Cleanup(func() {
			if p, err := os.FindProcess(innerPID); err == nil {
				_ = p.Kill()
			}
		})
		inner, err := platform.ProcOf(innerPID)
		if err != nil {
			t.Fatal(err)
		}

		chain, err := platform.Ancestors(innerPID, 8)
		if err != nil {
			t.Fatal(err)
		}
		if len(chain) < 2 || chain[0].PID != outer.Process.Pid || chain[1].PID != os.Getpid() {
			t.Fatalf("chain = %+v, want the outer helper (%d), then this test (%d)", chain, outer.Process.Pid, os.Getpid())
		}
		for _, p := range chain[:2] {
			if !sameExe(p.Exe, os.Args[0]) {
				t.Errorf("Exe = %q, want the base name of %q", p.Exe, os.Args[0])
			}
			if p.Start.IsZero() || p.Start.After(time.Now()) || !p.Start.Equal(p.Start.Truncate(time.Millisecond)) {
				t.Errorf("Start = %v, want a past time in whole milliseconds", p.Start)
			}
			if !platform.Alive(p) {
				t.Errorf("Alive(%+v) = false", p)
			}
		}
		if !platform.Alive(inner) {
			t.Error("Alive(inner) = false")
		}
		reused := inner
		reused.Start = inner.Start.Add(-time.Hour)
		if platform.Alive(reused) {
			t.Error("Alive is true for the pid with another start time (EC-28)")
		}

		// The outer helper exits: the inner one's chain no longer holds it (EC-28).
		_ = outer.Process.Kill()
		_ = outer.Wait()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			chain, err = platform.Ancestors(innerPID, 8)
			if err == nil && (len(chain) == 0 || chain[0].PID != outer.Process.Pid) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("after the parent's exit, chain = %+v (%v)", chain, err)
			}
		}
	})
}

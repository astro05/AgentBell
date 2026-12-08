// SPDX-License-Identifier: MIT

package platform_test

import (
	"os"
	"testing"

	"github.com/astro05/AgentBell/internal/platform"
)

func noEnv(string) string { return "" }

func TestDetectTerminal(t *testing.T) {
	t.Run("SPEC-001-AC-12 a terminal is raw, pipes are none", func(t *testing.T) {
		in, out := openTerminal(t)
		if got := platform.DetectTerminal(in, out, noEnv); got != platform.TerminalRaw {
			t.Errorf("terminal: got %v; want TerminalRaw", got)
		}

		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		defer w.Close()
		if got := platform.DetectTerminal(r, w, noEnv); got != platform.TerminalNone {
			t.Errorf("pipes: got %v; want TerminalNone", got)
		}
	})
}

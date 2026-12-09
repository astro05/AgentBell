// SPDX-License-Identifier: MIT

package e2e

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLogCantBeWritten(t *testing.T) {
	// The doctor report of this AC comes with T-16.
	t.Run("SPEC-001-AC-29 config list works as usual when the log can't be written", func(t *testing.T) {
		home := t.TempDir()
		// A regular file sits where the state folder should be.
		state := filepath.Dir(logFile(home))
		writeFile(t, state, "in the way")

		l := list(t, isolatedEnv(home)) // exit 0, nothing on stderr, one document

		if got := l.settings(); got != defaultSettings || len(l.Problems) != 0 {
			t.Errorf("config list printed the settings\n%sand the problems %s; want the defaults and no problem", got, l.problems())
		}
		r := runIn(t, isolatedEnv(home), agentbell, "config", "list")
		if r.code != 0 || r.stdout == "" || r.stderr != "" {
			t.Errorf("config list: exit %d, stdout %q, stderr %q; want exit 0, the settings, and nothing on stderr", r.code, r.stdout, r.stderr)
		}
		if b, err := os.ReadFile(state); err != nil || string(b) != "in the way" {
			t.Errorf("the file in the state folder's place now holds %q (%v); want it untouched", b, err)
		}
	})
}

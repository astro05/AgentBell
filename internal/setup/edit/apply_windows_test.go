// SPDX-License-Identifier: MIT

package edit_test

import (
	"os"
	"testing"

	"github.com/astro05/AgentBell/internal/setup/edit"
)

func TestApplyWhileTheFileIsOpen(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-11 a file another program holds open is tried three times", func(t *testing.T) {
		// os.Open shares reading and writing, not deleting: as an Agent that keeps its settings
		// open does. Windows then refuses to rename another file over it.
		hold := func(path string) *os.File {
			t.Helper()
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = f.Close() })
			return f
		}
		noBackup := func(path string) edit.Change { // the rename over the file itself is the one that counts
			return edit.Change{Path: path, Format: edit.FormatJSON, Before: []byte(original), After: []byte(changed), NoBackup: true}
		}

		// Let go during the second wait: the third try gets through.
		path := settingsFile(t)
		held := hold(path)
		waits := 0
		edit.OnRenameWait(t, func() {
			if waits++; waits == 2 {
				_ = held.Close()
			}
		})
		if r := edit.Apply([]edit.Change{noBackup(path)}, edit.ApplyOptions{})[0]; r.Err != nil || waits != 2 {
			t.Errorf("a file let go before the third try: Apply returned %v after %d waits; want it written after two", r.Err, waits)
		}
		if got := read(t, path); string(got) != changed {
			t.Errorf("a file let go before the third try: it holds %q; want the change", got)
		}

		// Never let go: E_FILE_WRITE after the three tries, and nothing changed.
		path = settingsFile(t)
		hold(path)
		waits = 0
		edit.OnRenameWait(t, func() { waits++ })
		r := edit.Apply([]edit.Change{noBackup(path)}, edit.ApplyOptions{})[0]
		if codeOf(r.Err) != edit.CodeFileWrite || waits != 2 {
			t.Errorf("a file never let go: Apply returned %v after %d waits; want E_FILE_WRITE after three tries, two waits between them", r.Err, waits)
		}
		if got := read(t, path); string(got) != original {
			t.Errorf("a file never let go: it holds %q; want it as it was", got)
		}
		if left := leftovers(t, path); len(left) != 0 {
			t.Errorf("a file never let go: temporary files are left: %q", left)
		}
	})
}

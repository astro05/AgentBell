// SPDX-License-Identifier: MIT

package setup_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/setup"
)

func TestStatus(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-17 a Hook whose program is gone is stale, and setup rewrites it", func(t *testing.T) {
		fake := fakeJSON()
		b := newBox(t, fake)
		// AgentBell was set up from a folder that is deleted later, e.g. a download folder.
		old := filepath.Join(b.home, "Downloads", "agentbell")
		b.write(t, "Downloads/agentbell", []byte{})
		b.exe = old
		if got := b.run(t, "setup", "--agents", "fake-json", "--yes"); got.exit != 0 {
			t.Fatalf("setup: exit %d, stderr %q", got.exit, got.stderr)
		}
		if doc := b.status(t); doc.Problems != 0 || doc.Agents[0].Hook != "installed" {
			t.Fatalf("status after setup: hook %q, %d problems; want installed and none", doc.Agents[0].Hook, doc.Problems)
		}
		if err := os.Remove(old); err != nil {
			t.Fatal(err)
		}
		b.exe = "" // the program runs from its new place now

		doc := b.status(t)
		a := doc.Agents[0]
		if a.Hook != "stale" || a.Problem == "" || doc.Problems != 1 || a.Events["done"] != "stale" {
			t.Errorf("status: hook %q, problem %q, events %v, %d problems; want stale with one problem", a.Hook, a.Problem, a.Events, doc.Problems)
		}
		if doc.AgentBell.Executable != b.program() {
			t.Errorf("status names the program %q; want %q", doc.AgentBell.Executable, b.program())
		}
		text := b.run(t, "status")
		if text.exit != 0 || !strings.Contains(text.stdout, "stale") || !strings.Contains(text.stdout, "Fake JSON: the hook's program is gone; run 'agentbell setup' again") {
			t.Errorf("status: exit %d, stdout\n%s\nwant the Hook shown as stale, and what to do about it", text.exit, text.stdout)
		}

		got := b.run(t, "setup", "--agents", "fake-json", "--yes")
		if got.exit != 0 || !strings.HasSuffix(got.stdout, "Fake JSON: updated\n") || got.stderr != "" {
			t.Errorf("setup: exit %d, stdout %q, stderr %q; want 0 and the result updated", got.exit, got.stdout, got.stderr)
		}
		file := string(b.read(t, fake.File))
		if strings.Contains(file, "Downloads") || strings.Count(file, `"notify"`) != 3 {
			t.Errorf("after setup the file still names the old program, or has not three Hooks:\n%s", file)
		}
		if st := b.state(fake); st.State != setup.HookInstalled {
			t.Errorf("after setup Check is %q; want installed", st.State)
		}
		if doc := b.status(t); doc.Problems != 0 {
			t.Errorf("status after setup counts %d problems; want none", doc.Problems)
		}
	})
}

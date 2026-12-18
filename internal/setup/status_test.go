// SPDX-License-Identifier: MIT

package setup_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/cli/ui"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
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
		if text.exit != 0 || !strings.Contains(text.stdout, "stale") || !strings.Contains(text.stdout, "✗ Fake JSON  the hook's program is gone; run 'agentbell setup' again (E_HOOK_STALE)") {
			t.Errorf("status: exit %d, stdout\n%s\nwant the Hook shown as stale, and what to do about it", text.exit, text.stdout)
		}

		got := b.run(t, "setup", "--agents", "fake-json", "--yes")
		if got.exit != 0 || !strings.HasSuffix(got.stdout, "✓ Fake JSON  updated\n") || got.stderr != "" {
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

func TestStatusText(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-47 status fits an 80-column terminal, and has colour only on a terminal that shows it", func(t *testing.T) {
		// Paths of about 70 characters: long folder names under the home folder.
		long := &setuptest.Fake{ID: "fake-long", Name: "Fake Long", Format: edit.FormatJSON, Argv: true,
			File: ".config/a-rather-long-folder-name/agentbell-hooks/settings.json"}
		editor := &setuptest.Fake{ID: "fake-editor", Name: "Fake Editor", Format: edit.FormatJSON, File: ".fake-editor/settings.json",
			Why: "Fake Editor has no hook mechanism, and its extension is no longer maintained. Turn on its own sound notifications in its settings."}
		// Set up, and with a note too long for one line of Next steps.
		trust := &setuptest.Fake{ID: "fake-trust", Name: "Fake Trust With A Long Name", Format: edit.FormatJSON, Argv: true,
			File: ".fake-trust/settings.json", Trust: true,
			Note: "Trust the hook once in Fake Trust With A Long Name before it runs: open its settings, find the hooks, and allow AgentBell's"}
		b := newBox(t, long, editor, trust)
		if got := b.run(t, "setup", "--agents", "fake-trust", "--yes"); got.exit != 0 {
			t.Fatalf("setup: exit %d, stderr %q", got.exit, got.stderr)
		}
		path := filepath.Join(b.home, filepath.FromSlash(long.File))
		if n := len(path); n < 70 {
			t.Fatalf("the test needs a path of at least 70 characters; %q has %d", path, n)
		}

		b.width = 80
		got := b.run(t, "status")
		for _, line := range strings.Split(strings.TrimSuffix(got.stdout, "\n"), "\n") {
			if ui.Cells(line) > 80 {
				t.Errorf("at 80 columns, a line of %d: %q", ui.Cells(line), line)
			}
		}
		if strings.Contains(got.stdout, path) {
			t.Errorf("at 80 columns the path should wrap inside its column:\n%s", got.stdout)
		}
		if !strings.Contains(got.stdout, "│ "+filepath.Base(path)) {
			t.Errorf("the path's last part should start a line of its cell:\n%s", got.stdout)
		}
		wantNote := "" +
			"  – Fake Editor  Fake Editor has no hook mechanism, and its extension is no\n" +
			"                 longer maintained. Turn on its own sound notifications in its\n" +
			"                 settings.\n"
		if !strings.Contains(got.stdout, wantNote) {
			t.Errorf("at 80 columns the note should go on under its reason:\n%s\nwant\n%s", got.stdout, wantNote)
		}
		if !strings.Contains(got.stdout, "allow AgentBell's\n") {
			t.Errorf("the long note should end on a line of its own:\n%s", got.stdout)
		}

		b.width = 0
		got = b.run(t, "status")
		if !strings.Contains(got.stdout, "│ "+path+" │") {
			t.Errorf("not a terminal: the path should be whole on one line:\n%s", got.stdout)
		}
		if strings.Contains(got.stdout, "\x1b") {
			t.Errorf("without colour status printed an escape code:\n%q", got.stdout)
		}
		for _, whole := range []string{editor.Why, "  Program   " + b.program()} {
			if !strings.Contains(got.stdout, whole+"\n") {
				t.Errorf("not a terminal: %q should be whole on one line:\n%s", whole, got.stdout)
			}
		}

		b.color = true
		got = b.run(t, "status")
		for _, want := range []string{
			"\x1b[1mAgentBell dev\x1b[0m\n",
			"\x1b[1mNext steps\x1b[0m\n",
			"\x1b[1mNotes\x1b[0m\n",
			"\x1b[31m✗\x1b[0m Fake Long", // installed, no hook
			"\x1b[32m✓\x1b[0m yes",       // installed
			"\x1b[33m!\x1b[0m needs-trust",
			"\x1b[2m–\x1b[0m unsupported",
			"\x1b[36m→\x1b[0m agentbell setup --agents fake-long",
		} {
			if !strings.Contains(got.stdout, want) {
				t.Errorf("with colour status lacks %q:\n%q", want, got.stdout)
			}
		}
	})
}

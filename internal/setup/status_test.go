// SPDX-License-Identifier: MIT

package setup_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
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

// withForms is a fake Integration whose Agent has other Forms.
type withForms struct {
	*setuptest.Fake
	forms []setup.Form
}

func (w withForms) Forms() []setup.Form { return w.forms }

func TestStatusForms(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-63 status shows the Forms of the Agents that are installed", func(t *testing.T) {
		three := []setup.Form{
			{Name: "Fake desktop app", Hooks: setup.FormHooksYes, Note: "Restart the app if it was open during setup."},
			{Name: "Fake IDE extension", Hooks: setup.FormUnconfirmed, Note: "Its docs don't say."},
			{Name: "Fake cloud", Hooks: setup.FormNone, Note: "It runs elsewhere."},
		}
		here, away, plain := fakeJSON(), fakeLine(), &setuptest.Fake{ID: "fake-plain", Name: "Fake Plain", Format: edit.FormatJSON, File: ".fake-plain/settings.json"}
		b := newBox(t, withForms{here, three}, withForms{away, three[:1]}, plain)
		b.write(t, ".fake-json/keep", nil)  // installed
		b.write(t, ".fake-plain/keep", nil) // installed, no Forms

		got := b.run(t, "status", "--json")
		var doc struct {
			Agents []struct {
				ID    string       `json:"id"`
				Forms []setup.Form `json:"forms"`
			} `json:"agents"`
		}
		if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil || len(doc.Agents) != 3 {
			t.Fatalf("status --json: %v, %d agents\n%s", err, len(doc.Agents), got.stdout)
		}
		if !slices.Equal(doc.Agents[0].Forms, three) || !slices.Equal(doc.Agents[1].Forms, three[:1]) || doc.Agents[2].Forms == nil || len(doc.Agents[2].Forms) != 0 {
			t.Errorf("forms = %+v, %+v, %+v; want the three, the one, and an empty list", doc.Agents[0].Forms, doc.Agents[1].Forms, doc.Agents[2].Forms)
		}
		if !strings.Contains(got.stdout, `"forms":[]`) && !strings.Contains(got.stdout, `"forms": []`) {
			t.Errorf("an Agent without Forms has no empty forms list:\n%s", got.stdout)
		}

		text := b.run(t, "status").stdout
		_, section, found := strings.Cut(text, "\nApps and IDEs\n")
		want := "  What each vendor documents; docs/acceptance/apps.md in the repository says what was run.\n" +
			"  \u2713 Fake JSON  Fake desktop app: Restart the app if it was open during setup.\n" +
			"  \u00b7 Fake JSON  Fake IDE extension: not confirmed: Its docs don't say.\n" +
			"  \u2013 Fake JSON  Fake cloud: not heard: It runs elsewhere.\n"
		if !found || section != want {
			t.Errorf("status ends with\n%s\nwant\n%s\nin\n%s", section, want, text)
		}

		// No installed Agent has Forms: no section.
		none := newBox(t, withForms{fakeLine(), three[:1]}, plain)
		if text := none.run(t, "status").stdout; strings.Contains(text, "Apps and IDEs") {
			t.Errorf("status has the section with no installed Agent that has Forms:\n%s", text)
		}
	})
}

func TestStatusRunning(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-49 an Agent set up before start hooks is partial; one that can't report running has no running key", func(t *testing.T) {
		start := fakeJSON() // set up by a version before start hooks: done, waiting and error
		start.Only = []alert.Event{alert.EventDone, alert.EventWaiting, alert.EventError}
		other := fakeLine() // offers no running, as Aider and Cline
		b := newBox(t, start, other)
		if got := b.run(t, "setup", "--agents", "fake-json,fake-line", "--yes"); got.exit != 0 {
			t.Fatalf("setup: exit %d, stderr %q", got.exit, got.stderr)
		}
		// This version offers running too.
		start.Only = append(start.Only, alert.EventRunning)

		doc := b.status(t)
		byID := map[string]int{}
		for i, a := range doc.Agents {
			byID[a.ID] = i
		}
		a := doc.Agents[byID["fake-json"]]
		if a.Hook != "partial" || a.Events["running"] != "absent" || a.Events["done"] != "installed" {
			t.Errorf("fake-json: hook %q, events %v; want partial, running absent, done installed", a.Hook, a.Events)
		}
		o := doc.Agents[byID["fake-line"]]
		if _, has := o.Events["running"]; o.Hook != "installed" || has {
			t.Errorf("fake-line: hook %q, events %v; want installed and no running key", o.Hook, o.Events)
		}
		text := b.run(t, "status")
		if !strings.Contains(text.stdout, "Fake JSON  some events have no hook") || !strings.Contains(text.stdout, "agentbell setup --agents fake-json") {
			t.Errorf("status:\n%s\nwant the Next steps line of EC-30 for Fake JSON", text.stdout)
		}
		if strings.Contains(text.stdout, "Fake Line  some events") {
			t.Errorf("status:\n%s\nwant no Next steps line for Fake Line", text.stdout)
		}
		// setup adds the start hook only.
		if got := b.run(t, "setup", "--agents", "fake-json", "--yes"); got.exit != 0 {
			t.Fatalf("setup: exit %d, stderr %q", got.exit, got.stderr)
		}
		if st := b.state(start); st.State != setup.HookInstalled || st.Events[alert.EventRunning] != setup.HookInstalled {
			t.Errorf("after setup Check is %q with events %v; want installed, running too", st.State, st.Events)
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

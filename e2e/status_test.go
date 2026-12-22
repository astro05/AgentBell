// SPDX-License-Identifier: MIT

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/setup/edit"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

// statusDoc is the JSON document of status (SPEC-Setup-001 §3.1), field for field.
type statusDoc struct {
	SchemaVersion int `json:"schemaVersion"`
	AgentBell     struct {
		Version    string `json:"version"`
		Executable string `json:"executable"`
		OnPath     bool   `json:"onPath"`
	} `json:"agentbell"`
	Agents   []statusAgent `json:"agents"`
	Problems int           `json:"problems"`
}

type statusAgent struct {
	ID              string              `json:"id"`
	Name            string              `json:"name"`
	Tier            string              `json:"tier"`
	Supported       bool                `json:"supported"`
	Reason          string              `json:"reason"`
	Installed       bool                `json:"installed"`
	Version         string              `json:"version"`
	Evidence        string              `json:"evidence"`
	Hook            string              `json:"hook"`
	Events          map[string]string   `json:"events"`
	Files           []string            `json:"files"`
	AlsoRunsHooksOf []string            `json:"alsoRunsHooksOf"`
	Notes           []string            `json:"notes"`
	Problem         string              `json:"problem"`
	Forms           []map[string]string `json:"forms"` // the Agent's other Forms (D30): none for the fakes
}

// The words of the fake Agent that can't have a Hook, and of the one that must be trusted.
const (
	noHooks   = "Fake Editor has no hook mechanism. Turn on its own sounds."
	trustNote = "Trust the hook once in Fake Trust: run /hooks"
)

// everyState makes a machine with one fake Agent in each state a Hook can be in, in this order:
// installed, absent, outdated, stale, needs-trust, partial, blocked, unsupported.
func everyState(t *testing.T) (machine, []*setuptest.Fake) {
	t.Helper()
	agent := func(id, name string) *setuptest.Fake {
		return &setuptest.Fake{ID: id, Name: name, Format: edit.FormatJSON, Argv: true, File: "." + id + "/settings.json"}
	}
	fakes := []*setuptest.Fake{
		agent("s-installed", "Fake Installed"),
		agent("s-absent", "Fake Absent"),
		agent("s-outdated", "Fake Outdated"),
		agent("s-stale", "Fake Stale"),
		agent("s-trust", "Fake Trust"),
		agent("s-partial", "Fake Partial"),
		agent("s-blocked", "Fake Blocked"),
		{ID: "s-editor", Name: "Fake Editor", Format: edit.FormatJSON, File: ".s-editor/settings.json", Why: noHooks},
	}
	fakes[0].VersionArgv = []string{os.Args[0], helperVersion}
	fakes[4].Trust, fakes[4].Note = true, trustNote
	m := newMachine(t, fakes, "s-absent", "s-editor").offPath(t)
	if got := m.run(t, "setup", "--agents", "s-installed,s-trust,s-partial", "--yes"); got.code != 0 {
		t.Fatalf("setup: exit %d, stderr %q", got.code, got.stderr)
	}

	// Partial: two of the three Hooks are taken out by hand.
	var file struct {
		Hooks map[string]json.RawMessage `json:"hooks"`
	}
	partial := m.path(fakes[5].File)
	if err := json.Unmarshal([]byte(readFile(t, partial)), &file); err != nil {
		t.Fatal(err)
	}
	delete(file.Hooks, "Notification")
	delete(file.Hooks, "StopFailure")
	b, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, partial, string(b))

	// Outdated: an agentbell at another place, which is still there. Stale: one that is gone.
	hookOf := func(id, program string) string {
		b, err := json.Marshal(map[string]any{"hooks": map[string]any{"Stop": []any{
			map[string]any{"command": program, "args": []string{"notify", "--agent", id, "--event", "done"}},
		}}})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	writeFile(t, m.path("old/agentbell"), "")
	writeFile(t, m.path(fakes[2].File), hookOf("s-outdated", m.path("old/agentbell")))
	writeFile(t, m.path(fakes[3].File), hookOf("s-stale", m.path("gone/agentbell")))
	writeFile(t, m.path(fakes[6].File), `{"hooks": [`)
	return m, fakes
}

func TestStatus(t *testing.T) {
	wantHooks := []string{"installed", "absent", "outdated", "stale", "needs-trust", "partial", "blocked", "unsupported"}
	wantMarks := []string{"✓", "·", "!", "✗", "!", "!", "✗", "–"}

	t.Run("SPEC-Setup-001-AC-27 status lists every Agent and the state of its Hook", func(t *testing.T) {
		m, fakes := everyState(t)
		before := m.tree(t)
		got := m.run(t, "status")
		if got.code != 0 || got.stderr != "" {
			t.Fatalf("status: exit %d, stderr %q", got.code, got.stderr)
		}
		head, rest, _ := strings.Cut(got.stdout, "\n\n")
		if want := "AgentBell dev\n  Program   " + fakebell(t) + "\n  On PATH   ✗ no"; head != want {
			t.Errorf("status starts with\n%s\nwant\n%s", head, want)
		}
		table, after, _ := strings.Cut(rest, "\n\n")
		lines := strings.Split(table, "\n")
		if len(lines) < 4 || !strings.HasPrefix(lines[0], "╭") || !strings.HasPrefix(lines[2], "├") || !strings.HasPrefix(lines[len(lines)-1], "╰") {
			t.Fatalf("status has no rounded box:\n%s", table)
		}
		var rows [][]string
		for _, line := range append(lines[1:2], lines[3:len(lines)-1]...) {
			cells := strings.Split(line, "│")
			for i := range cells {
				cells[i] = strings.TrimSpace(cells[i])
			}
			rows = append(rows, cells[1:len(cells)-1])
		}
		want := [][]string{{"Agent", "Installed", "Hook", "Settings file"}}
		for i, f := range fakes {
			installed, hook, where := "✓ yes", wantMarks[i]+" "+wantHooks[i], m.path(f.File)
			switch f.ID {
			case "s-installed":
				installed = "✓ fake-agent 4.5.6"
			case "s-absent":
				installed = "· no"
			case "s-editor":
				installed, where = "· no", "no hooks: see the notes below"
			}
			want = append(want, []string{f.Name, installed, hook, where})
		}
		if !slices.EqualFunc(rows, want, func(a, b []string) bool { return slices.Equal(a, b) }) {
			t.Errorf("status lists\n%s\nwant the rows\n%q", table, want)
		}
		wantAfter := "Next steps\n" +
			"  ! Fake Outdated  the hook is outdated\n" +
			"                   → agentbell setup --agents s-outdated\n" +
			"  ✗ Fake Stale     the hook's program is gone; run 'agentbell setup' again (E_HOOK_STALE)\n" +
			"  ! Fake Trust     " + trustNote + "\n" +
			"  ! Fake Partial   some events have no hook\n" +
			"                   → agentbell setup --agents s-partial\n" +
			"  ✗ Fake Blocked   the file can't be read; fix it or remove it (E_PARSE)\n" +
			"\n" +
			"Notes\n" +
			"  – Fake Editor  " + noHooks + "\n" +
			"  Instead, agentbell run -- <command> alerts when any command ends.\n"
		if after != wantAfter {
			t.Errorf("after the table status says\n%s\nwant\n%s", after, wantAfter)
		}
		// status only looks: not one byte differs, AgentBell's own log included.
		if diff := changed(before, m.tree(t)); len(diff) != 0 {
			t.Errorf("status wrote: %q", diff)
		}
	})

	t.Run("SPEC-Setup-001-AC-28 status as one JSON document", func(t *testing.T) {
		m, fakes := everyState(t)
		got := m.run(t, "status", "--json")
		var doc statusDoc
		decode(t, got.stdout, &doc)
		if got.code != 0 || got.stderr != "" || doc.SchemaVersion != 1 || doc.Problems != 2 || len(doc.Agents) != len(fakes) {
			t.Fatalf("status --json: exit %d, stderr %q, schema %d, %d problems, %d agents; want 0, nothing, 1, 2 problems and every Agent",
				got.code, got.stderr, doc.SchemaVersion, doc.Problems, len(doc.Agents))
		}
		if doc.AgentBell.Version != "dev" || doc.AgentBell.Executable != fakebell(t) || doc.AgentBell.OnPath {
			t.Errorf("the document says of AgentBell %+v; want dev, %s, not on PATH", doc.AgentBell, fakebell(t))
		}
		wantEvents := map[string]map[string]string{
			"s-installed": {"done": "installed", "waiting": "installed", "error": "installed"},
			"s-absent":    {"done": "absent", "waiting": "absent", "error": "absent"},
			"s-outdated":  {"done": "outdated", "waiting": "absent", "error": "absent"},
			"s-stale":     {"done": "stale", "waiting": "absent", "error": "absent"},
			"s-trust":     {"done": "installed", "waiting": "installed", "error": "installed"},
			"s-partial":   {"done": "installed", "waiting": "absent", "error": "absent"},
			"s-blocked":   {},
			"s-editor":    {},
		}
		wantProblem := map[string]string{"s-stale": "E_HOOK_STALE", "s-blocked": "E_PARSE"}
		for i, f := range fakes {
			a := doc.Agents[i]
			want := statusAgent{
				ID: f.ID, Name: f.Name, Tier: "should", Supported: true, Installed: true,
				Evidence: m.path("."+f.ID) + " exists", Hook: wantHooks[i], Events: wantEvents[f.ID],
				Files: []string{m.path(f.File)}, AlsoRunsHooksOf: []string{}, Notes: []string{}, Problem: wantProblem[f.ID],
				Forms: []map[string]string{},
			}
			switch f.ID {
			case "s-installed":
				want.Version = "fake-agent 4.5.6"
			case "s-absent":
				want.Installed, want.Evidence = false, ""
			case "s-trust":
				want.Notes = []string{trustNote}
			case "s-editor":
				want.Tier, want.Supported, want.Reason, want.Installed, want.Evidence, want.Files = "unsupported", false, noHooks, false, "", []string{}
			}
			if fmt.Sprintf("%+v", a) != fmt.Sprintf("%+v", want) {
				t.Errorf("the document's Agent %d is\n%+v\nwant\n%+v", i+1, a, want)
			}
		}
	})

	t.Run("SPEC-Setup-001-AC-29 a version command that hangs doesn't hold status up", func(t *testing.T) {
		var fakes []*setuptest.Fake
		for i := range 18 {
			id := fmt.Sprintf("agent-%02d", i+1)
			fakes = append(fakes, &setuptest.Fake{ID: id, Name: "Agent " + id, Format: edit.FormatJSON, Argv: true, File: "." + id + "/settings.json"})
		}
		// One Agent's version command never answers. The others have none here: this test binary
		// would play it, and one built with -race takes a second to exit, which is not what is
		// timed (TestStatus AC-27 has a version command that answers).
		fakes[6].VersionArgv = []string{os.Args[0], helperHang}
		m := newMachine(t, fakes)
		m.run(t, "version") // the first run of a new program is not AgentBell's time (see TestMain)

		start := time.Now()
		got := m.run(t, "status", "--json")
		took := time.Since(start)
		var doc statusDoc
		decode(t, got.stdout, &doc)
		if got.code != 0 || len(doc.Agents) != 18 {
			t.Fatalf("status --json: exit %d, %d agents, stderr %q", got.code, len(doc.Agents), got.stderr)
		}
		if took > 3*time.Second {
			t.Errorf("status took %v; want it done within 3 s", took)
		}
		for _, a := range doc.Agents {
			if a.Version != "" || !a.Installed {
				t.Errorf("%s: installed %v, version %q; want installed, and no version", a.ID, a.Installed, a.Version)
			}
		}
	})
}

func TestStatusNextSteps(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-46 next steps say all is well, or name the installed Agent without a Hook", func(t *testing.T) {
		agent := func(id, name string) *setuptest.Fake {
			return &setuptest.Fake{ID: id, Name: name, Format: edit.FormatJSON, Argv: true, File: "." + id + "/settings.json"}
		}
		editor := &setuptest.Fake{ID: "n-editor", Name: "Fake Editor", Format: edit.FormatJSON, File: ".n-editor/settings.json", Why: noHooks}
		nextSteps := func(fakes []*setuptest.Fake) string {
			t.Helper()
			m := newMachine(t, fakes, "n-missing", "n-editor")
			if got := m.run(t, "setup", "--agents", "n-done", "--yes"); got.code != 0 {
				t.Fatalf("setup: exit %d, stderr %q", got.code, got.stderr)
			}
			got := m.run(t, "status")
			if got.code != 0 {
				t.Fatalf("status: exit %d, stderr %q", got.code, got.stderr)
			}
			_, after, _ := strings.Cut(got.stdout, "Next steps\n")
			steps, _, _ := strings.Cut(after, "\n\n") // Notes follow after a blank line
			return steps + "\n"
		}

		fakes := []*setuptest.Fake{agent("n-done", "Fake Done"), agent("n-missing", "Fake Missing"), editor}
		if got, want := nextSteps(fakes), "  ✓ Every installed agent will alert you.\n"; got != want {
			t.Errorf("with every installed Agent set up, next steps are\n%s\nwant\n%s", got, want)
		}

		fakes = append(fakes, agent("n-new", "Fake New"))
		want := "" +
			"  ✗ Fake New  installed, no hook\n" +
			"              → agentbell setup --agents n-new\n"
		if got := nextSteps(fakes); got != want {
			t.Errorf("with an installed Agent without a Hook, next steps are\n%s\nwant\n%s", got, want)
		}
	})
}

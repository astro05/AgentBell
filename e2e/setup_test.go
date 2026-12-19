// SPDX-License-Identifier: MIT

package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup/edit"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

// The settings of a user, with things in them that are none of AgentBell's business.
const userSettings = "{\n  \"model\": \"opus\",\n  \"env\": { \"API_KEY\": \"API_KEY_SECRET_123\" }\n}\n"

const readmePointer = "To remove the agentbell program itself, see \"Uninstall\" in the README.\n"

// changesDoc is the JSON document of setup and uninstall (SPEC-Setup-001 §3.1), field for field.
type changesDoc struct {
	SchemaVersion int  `json:"schemaVersion"`
	DryRun        bool `json:"dryRun"`
	Agents        []struct {
		ID      string `json:"id"`
		Result  string `json:"result"`
		Code    string `json:"code"`
		Changes []struct {
			File    string   `json:"file"`
			Summary []string `json:"summary"`
			Backup  string   `json:"backup"`
		} `json:"changes"`
		Notes []string `json:"notes"`
	} `json:"agents"`
}

// decode reads stdout as exactly one JSON document of the shape of into: no field more, and
// nothing after it.
func decode(t *testing.T, stdout string, into any) {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(stdout))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		t.Fatalf("stdout is not the JSON document of the spec: %v\n%s", err, stdout)
	}
	if dec.More() {
		t.Fatalf("stdout holds more than one JSON document:\n%s", stdout)
	}
	for _, list := range []string{`"changes": null`, `"notes": null`, `"summary": null`, `"agents": null`, `"files": null`} {
		if strings.Contains(stdout, list) {
			t.Errorf("stdout has %s; want an empty list", list)
		}
	}
}

func TestSetup(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-01 setup adds a Hook for each Event and keeps the rest of the file", func(t *testing.T) {
		fake := fakeJSON()
		m := newMachine(t, []*setuptest.Fake{fake})
		file := m.path(fake.File)
		writeFile(t, file, userSettings)
		got := m.run(t, "setup", "--agents", "fake-json", "--yes")
		want := "Fake JSON\n  " + file + "\n" +
			"    + Stop hook: notify --agent fake-json --event done\n" +
			"    + Notification hook: notify --agent fake-json --event waiting\n" +
			"    + StopFailure hook: notify --agent fake-json --event error\n" +
			"    backup → " + file + edit.BackupSuffix + "\n" +
			"✓ Fake JSON  installed\n"
		if got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Errorf("setup: exit %d, stderr %q, stdout\n%s\nwant 0, nothing and\n%s", got.code, got.stderr, got.stdout, want)
		}
		after := readFile(t, file)
		var doc struct {
			Model string `json:"model"`
			Hooks map[string][]struct {
				Command string   `json:"command"`
				Args    []string `json:"args"`
			} `json:"hooks"`
		}
		if err := json.Unmarshal([]byte(after), &doc); err != nil {
			t.Fatalf("after setup the file is no JSON: %v\n%s", err, after)
		}
		for list, event := range map[string]string{"Stop": "done", "Notification": "waiting", "StopFailure": "error"} {
			wantArgs := []string{"notify", "--agent", "fake-json", "--event", event}
			if hooks := doc.Hooks[list]; len(hooks) != 1 || hooks[0].Command != fakebell(t) || !slices.Equal(hooks[0].Args, wantArgs) {
				t.Errorf("%s holds %+v; want one Hook that runs %s with %q", list, hooks, fakebell(t), wantArgs)
			}
		}
		// The file is what it was, with text put in at one place.
		at := 0
		for at < len(userSettings) && at < len(after) && userSettings[at] == after[at] {
			at++
		}
		if !strings.HasSuffix(after, userSettings[at:]) || len(after) <= len(userSettings) {
			t.Errorf("after setup the file is not the old one with text inserted at one place:\n%s", after)
		}
		if backup := readFile(t, file+edit.BackupSuffix); backup != userSettings {
			t.Errorf("the backup holds %q; want the file as it was", backup)
		}
	})

	t.Run("SPEC-Setup-001-AC-50 a start hook is set up, checked and removed as the other Hooks", func(t *testing.T) {
		fake := fakeJSON()
		fake.Only = []alert.Event{alert.EventDone, alert.EventWaiting, alert.EventError, alert.EventRunning}
		m := newMachine(t, []*setuptest.Fake{fake})
		file := m.path(fake.File)
		writeFile(t, file, userSettings)
		got := m.run(t, "setup", "--agents", "fake-json", "--yes")
		if got.code != 0 || !strings.Contains(got.stdout, "    + UserPromptSubmit hook: notify --agent fake-json --event running\n") || !strings.HasSuffix(got.stdout, "✓ Fake JSON  installed\n") {
			t.Errorf("setup: exit %d, stderr %q, stdout\n%s\nwant the start hook added with the others", got.code, got.stderr, got.stdout)
		}
		after := readFile(t, file)
		var doc struct {
			Hooks map[string][]struct {
				Args []string `json:"args"`
			} `json:"hooks"`
		}
		if err := json.Unmarshal([]byte(after), &doc); err != nil || len(doc.Hooks["UserPromptSubmit"]) != 1 || !slices.Equal(doc.Hooks["UserPromptSubmit"][0].Args, []string{"notify", "--agent", "fake-json", "--event", "running"}) {
			t.Errorf("after setup the file has no start hook (%v):\n%s", err, after)
		}
		if again := m.run(t, "setup", "--agents", "fake-json", "--yes"); again.code != 0 || readFile(t, file) != after || strings.Contains(again.stdout, "+ ") {
			t.Errorf("setup again: exit %d, stdout\n%s\nwant no change", again.code, again.stdout)
		}
		if got := m.run(t, "uninstall", "--all", "--yes"); got.code != 0 || readFile(t, file) != userSettings {
			t.Errorf("uninstall: exit %d, stderr %q; the file is\n%s\nwant it as it was", got.code, got.stderr, readFile(t, file))
		}
	})

	t.Run("SPEC-Setup-001-AC-14 a dry run shows the changes and writes nothing", func(t *testing.T) {
		one, two := fakeJSON(), fakeTOML()
		m := newMachine(t, []*setuptest.Fake{one, two})
		writeFile(t, m.path(one.File), userSettings)
		writeFile(t, m.path(two.File), "# API_KEY_SECRET_123\nmodel = \"o3\"\n")
		before := m.tree(t)

		text := m.run(t, "setup", "--all", "--dry-run")
		want := "Dry run · nothing is written\n" +
			"Fake JSON\n  " + m.path(one.File) + "\n" +
			"    + Stop hook: notify --agent fake-json --event done\n" +
			"    + Notification hook: notify --agent fake-json --event waiting\n" +
			"    + StopFailure hook: notify --agent fake-json --event error\n" +
			"    backup → " + m.path(one.File) + edit.BackupSuffix + "\n" +
			"Fake TOML\n  " + m.path(two.File) + "\n" +
			"    + the hooks: agentbell notify --agent fake-toml\n" +
			"    backup → " + m.path(two.File) + edit.BackupSuffix + "\n" +
			"✓ Fake JSON  installed\n✓ Fake TOML  installed\n"
		if text.code != 0 || text.stdout != want {
			t.Errorf("setup --all --dry-run: exit %d, stdout\n%s\nwant 0 and\n%s", text.code, text.stdout, want)
		}
		asJSON := m.run(t, "setup", "--all", "--dry-run", "--json")
		var doc changesDoc
		decode(t, asJSON.stdout, &doc)
		if asJSON.code != 0 || doc.SchemaVersion != 1 || !doc.DryRun || len(doc.Agents) != 2 {
			t.Fatalf("setup --all --dry-run --json: exit %d, document %+v; want 0, a dry run of two Agents", asJSON.code, doc)
		}
		for i, f := range []*setuptest.Fake{one, two} {
			a := doc.Agents[i]
			if a.ID != f.ID || a.Result != "installed" || a.Code != "" || len(a.Changes) != 1 ||
				a.Changes[0].File != m.path(f.File) || a.Changes[0].Backup != m.path(f.File)+edit.BackupSuffix || len(a.Changes[0].Summary) == 0 {
				t.Errorf("the document's Agent %d is %+v; want %s with its file, a summary and the backup it would make", i+1, a, f.ID)
			}
		}
		for _, out := range []result{text, asJSON} {
			if strings.Contains(out.stdout+out.stderr, "API_KEY_SECRET_123") {
				t.Errorf("the output shows what a file holds:\n%s%s", out.stdout, out.stderr)
			}
		}
		// Nothing at all: no file, backup or temporary file, and no log or state of AgentBell's.
		if diff := changed(before, m.tree(t)); len(diff) != 0 {
			t.Errorf("the dry runs wrote: %q; want nothing", diff)
		}
		// Nor when the dry run fails: its failure is on stderr, and in no log.
		writeFile(t, m.path(one.File), `{"key": "API_KEY_SECRET_123", "hooks": [`)
		before = m.tree(t)
		failing := m.run(t, "setup", "--all", "--dry-run")
		if failing.code != 3 || !strings.Contains(failing.stderr, "(E_PARSE)") || !strings.Contains(failing.stderr, "(E_SETUP_PARTIAL)") || strings.Contains(failing.stdout+failing.stderr, "API_KEY_SECRET_123") {
			t.Errorf("a dry run with a broken file: exit %d, stderr %q; want 3 with E_PARSE and E_SETUP_PARTIAL, and nothing of the file", failing.code, failing.stderr)
		}
		if refused := m.run(t, "setup", "--agents", "nope", "--dry-run"); refused.code != 2 {
			t.Errorf("a dry run for an unknown agent: exit %d; want 2", refused.code)
		}
		if diff := changed(before, m.tree(t)); len(diff) != 0 {
			t.Errorf("the failing dry runs wrote: %q; want nothing", diff)
		}
		// --json without --yes has nobody to ask: it is refused, not carried out.
		if got := m.run(t, "setup", "--agents", "fake-toml", "--json"); got.code != 2 || !strings.Contains(got.stderr, "--json needs --yes") || got.stdout != "" {
			t.Errorf("setup --json without --yes: exit %d, stdout %q, stderr %q; want 2 and E_USAGE naming --yes", got.code, got.stdout, got.stderr)
		}
		if _, err := os.Stat(m.path(two.File) + edit.BackupSuffix); err == nil {
			t.Error("setup --json without --yes wrote")
		}
	})

	t.Run("SPEC-Setup-001-AC-19 which Agents are set up", func(t *testing.T) {
		fakes := []*setuptest.Fake{
			{ID: "a", Name: "Agent A", Format: edit.FormatJSON, Argv: true, File: ".a/settings.json"},
			{ID: "b", Name: "Agent B", Format: edit.FormatJSON, Argv: true, File: ".b/settings.json"},
			{ID: "u", Name: "Agent U", Format: edit.FormatJSON, File: ".u/settings.json", Why: "Agent U has no hook mechanism."},
		}
		installed := func(m machine, name string) bool { return strings.Contains(readFile(t, m.path(name)), `"notify"`) }

		m := newMachine(t, fakes, "b")
		got := m.run(t, "setup", "--agents", "a,b,u", "--yes")
		wantErr := "agentbell: Agent B isn't installed here; install it first (E_NOT_DETECTED)\n" +
			"agentbell: Agent U: Agent U has no hook mechanism. Instead, agentbell run -- <command> alerts when any command ends. (E_UNSUPPORTED)\n" +
			"agentbell: 2 of 3 agents failed (E_SETUP_PARTIAL)\n"
		if got.code != 3 || got.stderr != wantErr || !strings.HasSuffix(got.stdout, "✓ Agent A  installed\n") || !installed(m, ".a/settings.json") {
			t.Errorf("setup --agents a,b,u: exit %d, stdout %q, stderr\n%s\nwant 3, a installed, and\n%s", got.code, got.stdout, got.stderr, wantErr)
		}
		if _, err := os.Stat(m.path(".b")); err == nil || installed(m, ".u/settings.json") {
			t.Error("setup wrote for an Agent that isn't installed here, or for one that can't have a Hook")
		}

		m = newMachine(t, fakes, "b")
		got = m.run(t, "setup", "--all", "--yes")
		if got.code != 0 || got.stderr != "" || !strings.HasSuffix(got.stdout, "✓ Agent A  installed\n") || strings.Contains(got.stdout, "Agent B") || strings.Contains(got.stdout, "Agent U") {
			t.Errorf("setup --all: exit %d, stderr %q, stdout\n%s\nwant 0 and only Agent A set up", got.code, got.stderr, got.stdout)
		}

		m = newMachine(t, fakes, "b")
		before := m.agentFiles(t)
		got = m.run(t, "setup", "--agents", "nope")
		if want := "agentbell: unknown agent \"nope\"; the agents are: a, b, u (E_USAGE)\nRun 'agentbell help setup' for its usage.\n"; got.code != 2 || got.stderr != want || got.stdout != "" {
			t.Errorf("setup --agents nope: exit %d, stdout %q, stderr %q; want 2, nothing and %q", got.code, got.stdout, got.stderr, want)
		}
		got = m.run(t, "setup", "--agents", "a", "--all")
		if got.code != 2 || !strings.Contains(got.stderr, "--agents and --all can't be used together (E_USAGE)") || got.stdout != "" {
			t.Errorf("setup --agents a --all: exit %d, stdout %q, stderr %q; want 2 and E_USAGE", got.code, got.stdout, got.stderr)
		}
		if diff := changed(before, m.agentFiles(t)); len(diff) != 0 {
			t.Errorf("the refused commands wrote: %q", diff)
		}

		got = m.run(t, "setup", "--agents", "a,a", "--yes")
		if got.code != 0 || strings.Count(got.stdout, "✓ Agent A  installed\n") != 1 || strings.Count(readFile(t, m.path(".a/settings.json")), `"notify"`) != 3 {
			t.Errorf("setup --agents a,a: exit %d, stdout\n%s\nwant Agent A set up once", got.code, got.stdout)
		}
	})

	t.Run("SPEC-Setup-001-AC-20 without a terminal, setup and uninstall need to be told everything", func(t *testing.T) {
		fake := &setuptest.Fake{ID: "a", Name: "Agent A", Format: edit.FormatJSON, Argv: true, File: ".a/settings.json"}
		m := newMachine(t, []*setuptest.Fake{fake})
		before := m.agentFiles(t)
		for _, command := range []string{"setup", "uninstall"} {
			got := m.run(t, command)
			want := "agentbell: there is no terminal to pick the agents on; name them with --agents <id,…> or take all of them with --all (E_NEEDS_TERMINAL)\n"
			if got.code != 2 || got.stderr != want || got.stdout != "" {
				t.Errorf("%s: exit %d, stdout %q, stderr %q; want 2, nothing and %q", command, got.code, got.stdout, got.stderr, want)
			}
		}
		got := m.run(t, "setup", "--agents", "a")
		if want := "agentbell: there is no terminal to ask for confirmation; run it again with --yes (E_NEEDS_TERMINAL)\n"; got.code != 2 || got.stderr != want {
			t.Errorf("setup --agents a: exit %d, stderr %q; want 2 and %q", got.code, got.stderr, want)
		}
		if diff := changed(before, m.agentFiles(t)); len(diff) != 0 {
			t.Errorf("the refused commands wrote: %q", diff)
		}
		// The same for uninstall, once there is something to remove.
		m.run(t, "setup", "--agents", "a", "--yes")
		config, _, _ := ownFiles(m.home)
		writeFile(t, config, "{}\n")
		before = m.agentFiles(t)
		got = m.run(t, "uninstall", "--agents", "a", "--purge")
		if got.code != 2 || !strings.Contains(got.stderr, "run it again with --yes (E_NEEDS_TERMINAL)") || strings.Contains(got.stdout, "README") {
			t.Errorf("uninstall --agents a --purge: exit %d, stdout %q, stderr %q; want 2 naming --yes, and no word about what comes after", got.code, got.stdout, got.stderr)
		}
		if diff := changed(before, m.agentFiles(t)); len(diff) != 0 || readFile(t, config) == "" {
			t.Errorf("the refused uninstall wrote: %q, or deleted AgentBell's settings", diff)
		}
	})

	t.Run("SPEC-Setup-001-AC-21 at a terminal, setup asks before it writes", func(t *testing.T) {
		if !hasPty {
			t.Skip("needs a pseudo-terminal made by the test: Linux")
		}
		fake := &setuptest.Fake{ID: "a", Name: "Agent A", Format: edit.FormatJSON, Argv: true, File: ".a/settings.json"}
		m := newMachine(t, []*setuptest.Fake{fake})
		writeFile(t, m.path(fake.File), userSettings)
		before := m.agentFiles(t)
		unchanged := func(after string) {
			t.Helper()
			if diff := changed(before, m.agentFiles(t)); len(diff) != 0 {
				t.Errorf("setup %s wrote: %q", after, diff)
			}
		}
		const prompt = "? Apply these changes? [y/N] "

		code, shown := answerAtTerminal(t, m.environ, fakebell(t), prompt, "n\n", "setup", "--agents", "a")
		summary := strings.Index(shown, "+ Stop hook: notify --agent a --event done")
		asked := strings.Index(shown, prompt)
		if code != 0 || summary < 0 || asked < summary || !strings.Contains(shown[asked:], "Nothing changed.") || strings.Contains(shown, "installed") {
			t.Errorf("setup answered with n: exit %d, and the terminal showed\n%s\nwant 0, the summary, the question, then \"Nothing changed.\"", code, shown)
		}
		unchanged("answered with n")

		code, shown = answerAtTerminal(t, m.environ, fakebell(t), prompt, "\x03", "setup", "--agents", "a") // Ctrl+C
		if code != 130 || strings.Contains(shown, "installed") || strings.Contains(shown, "Nothing changed.") {
			t.Errorf("setup ended with Ctrl+C: exit %d, and the terminal showed\n%s\nwant 130 and no result", code, shown)
		}
		unchanged("ended with Ctrl+C")

		// And y does it.
		code, shown = answerAtTerminal(t, m.environ, fakebell(t), prompt, "y\n", "setup", "--agents", "a")
		if code != 0 || !strings.Contains(shown, "✓ Agent A  installed") || !strings.Contains(readFile(t, m.path(fake.File)), `"notify"`) {
			t.Errorf("setup answered with y: exit %d, and the terminal showed\n%s\nwant 0 and the Hooks written", code, shown)
		}
	})

	t.Run("SPEC-Setup-001-AC-33 at a terminal, setup and uninstall show the picker", func(t *testing.T) {
		if !hasPty {
			t.Skip("needs a pseudo-terminal made by the test: Linux")
		}
		a := &setuptest.Fake{ID: "a", Name: "Agent A", Format: edit.FormatJSON, Argv: true, File: ".a/settings.json"}
		b := &setuptest.Fake{ID: "b", Name: "Agent B", Format: edit.FormatJSON, Argv: true, File: ".b/settings.json"}
		m := newMachine(t, []*setuptest.Fake{a, b})
		m.run(t, "setup", "--agents", "a", "--yes")
		hooked := func(f *setuptest.Fake) bool { return strings.Contains(readFile(t, m.path(f.File)), `"notify"`) }

		// Both are ticked: a has the Hook, b is installed. Space unticks a, Enter goes on.
		code, shown := answerAtTerminal(t, m.environ, fakebell(t), "q cancels", " \r", "setup")
		if code != 0 || !strings.Contains(shown, "✓ Agent A  removed") || !strings.Contains(shown, "✓ Agent B  installed") || strings.Contains(shown, "Apply these changes?") {
			t.Errorf("setup with a unticked: exit %d, and the terminal showed\n%s\nwant a's hook taken out and b set up, without a question", code, shown)
		}
		if hooked(a) || !hooked(b) {
			t.Error("the files don't hold what was picked: b's hook only")
		}

		before := m.agentFiles(t)
		code, shown = answerAtTerminal(t, m.environ, fakebell(t), "q cancels", "\x03", "uninstall") // Ctrl+C
		if code != 130 || strings.Contains(shown, "removed") {
			t.Errorf("uninstall ended with Ctrl+C: exit %d, and the terminal showed\n%s\nwant 130 and no result", code, shown)
		}
		if diff := changed(before, m.agentFiles(t)); len(diff) != 0 {
			t.Errorf("the cancelled uninstall wrote: %q", diff)
		}

		// Only b has the Hook, so only b is ticked.
		code, shown = answerAtTerminal(t, m.environ, fakebell(t), "q cancels", "\r", "uninstall")
		if code != 0 || !strings.Contains(shown, "✓ Agent B  removed") || regexp.MustCompile(`(?m)^[✓·] Agent A `).MatchString(shown) || hooked(b) {
			t.Errorf("uninstall with Enter at once: exit %d, and the terminal showed\n%s\nwant b's hook only taken out", code, shown)
		}
	})

	t.Run("SPEC-Setup-001-AC-23 setup and uninstall as one JSON document", func(t *testing.T) {
		one, two := fakeJSON(), fakeTOML()
		one.Note = "Restart Fake JSON to load the hook."
		// agentbell is on PATH here, as the Hook of the second Agent needs it.
		m := newMachine(t, []*setuptest.Fake{one, two}).onPath(t)
		writeFile(t, m.path(one.File), userSettings)

		got := m.run(t, "setup", "--json", "--all", "--yes")
		var doc changesDoc
		decode(t, got.stdout, &doc)
		if got.code != 0 || got.stderr != "" || doc.SchemaVersion != 1 || doc.DryRun || len(doc.Agents) != 2 {
			t.Fatalf("setup --json: exit %d, stderr %q, document %+v", got.code, got.stderr, doc)
		}
		a, b := doc.Agents[0], doc.Agents[1]
		wantSummary := []string{
			"add Stop hook: notify --agent fake-json --event done",
			"add Notification hook: notify --agent fake-json --event waiting",
			"add StopFailure hook: notify --agent fake-json --event error",
		}
		if a.ID != "fake-json" || a.Result != "installed" || a.Code != "" || len(a.Changes) != 1 || a.Changes[0].File != m.path(one.File) ||
			!slices.Equal(a.Changes[0].Summary, wantSummary) || a.Changes[0].Backup != m.path(one.File)+edit.BackupSuffix ||
			!slices.Equal(a.Notes, []string{one.Note}) {
			t.Errorf("the first Agent is %+v; want fake-json installed, with its file, summary, backup and note", a)
		}
		// A file AgentBell made has nothing to back up.
		if b.ID != "fake-toml" || b.Result != "installed" || len(b.Changes) != 1 || b.Changes[0].Backup != "" || len(b.Notes) != 0 {
			t.Errorf("the second Agent is %+v; want fake-toml installed, without a backup or a note", b)
		}

		got = m.run(t, "uninstall", "--json", "--all", "--yes")
		doc = changesDoc{}
		decode(t, got.stdout, &doc)
		if got.code != 0 || got.stderr != "" || len(doc.Agents) != 2 {
			t.Fatalf("uninstall --json: exit %d, stderr %q, document %+v", got.code, got.stderr, doc)
		}
		for i, f := range []*setuptest.Fake{one, two} {
			a := doc.Agents[i]
			if a.ID != f.ID || a.Result != "removed" || a.Code != "" || len(a.Changes) != 1 || a.Changes[0].File != m.path(f.File) ||
				len(a.Changes[0].Summary) == 0 || a.Changes[0].Backup != "" {
				t.Errorf("uninstall's Agent %d is %+v; want %s removed, with its file and summary, and no backup kept", i+1, a, f.ID)
			}
		}
		if readFile(t, m.path(one.File)) != userSettings {
			t.Error("after uninstall the first file is not as it was")
		}
		if _, err := os.Stat(m.path(two.File)); err == nil {
			t.Error("after uninstall the file AgentBell made is still there")
		}

		// A failure is in the document too, and on stderr for a person.
		writeFile(t, m.path(one.File), `{"hooks": [`)
		got = m.run(t, "setup", "--json", "--agents", "fake-json", "--yes")
		doc = changesDoc{}
		decode(t, got.stdout, &doc)
		if got.code != 1 || len(doc.Agents) != 1 || doc.Agents[0].Result != "failed" || doc.Agents[0].Code != "E_PARSE" || !strings.Contains(got.stderr, "(E_PARSE)") {
			t.Errorf("setup --json of a broken file: exit %d, document %+v, stderr %q; want 1 and the Agent failed with E_PARSE", got.code, doc, got.stderr)
		}
	})

	t.Run("SPEC-Setup-001-AC-25 uninstall keeps AgentBell's own files, and --purge deletes them", func(t *testing.T) {
		one, two := fakeJSON(), fakeTOML()
		m := newMachine(t, []*setuptest.Fake{one, two})
		m.environ = with(m.environ, map[string]string{configVar: ""}) // the config file where it is by default
		writeFile(t, m.path(one.File), userSettings)
		config, state, cache := ownFiles(m.home)
		writeFile(t, config, "{\n  \"cooldownSeconds\": 5\n}\n") // so not the First setup
		if got := m.run(t, "setup", "--all", "--yes"); got.code != 0 {
			t.Fatalf("setup: exit %d, stderr %q", got.code, got.stderr)
		}
		writeFile(t, filepath.Join(cache, "sounds", "done.wav"), "RIFF")
		if readFile(t, filepath.Join(state, "agentbell.log")) == "" {
			t.Fatal("setup left no log")
		}
		program, err := os.ReadFile(fakebell(t))
		if err != nil {
			t.Fatal(err)
		}

		got := m.run(t, "uninstall", "--all", "--yes")
		if got.code != 0 || got.stderr != "" || !strings.Contains(got.stdout, "✓ Fake JSON  removed\n✓ Fake TOML  removed\n") || !strings.HasSuffix(got.stdout, readmePointer) {
			t.Errorf("uninstall: exit %d, stderr %q, stdout\n%s\nwant both removed, and the pointer to the README at the end", got.code, got.stderr, got.stdout)
		}
		if readFile(t, m.path(one.File)) != userSettings {
			t.Error("after uninstall the first file is not as it was")
		}
		if readFile(t, config) == "" || readFile(t, filepath.Join(state, "agentbell.log")) == "" || readFile(t, filepath.Join(cache, "sounds", "done.wav")) == "" {
			t.Error("uninstall without --purge deleted one of AgentBell's own files")
		}
		if readFile(t, m.record) != "" {
			t.Errorf("uninstall without --purge did outside HOME: %q", readFile(t, m.record))
		}

		got = m.run(t, "uninstall", "--all", "--yes", "--purge")
		want := "Nothing to remove.\nAlso to delete: AgentBell's own settings, log and cache\nDeleted AgentBell's own settings, log and cache.\n" + readmePointer
		if got.code != 0 || got.stderr != "" || got.stdout != want {
			t.Errorf("uninstall --purge: exit %d, stderr %q, stdout\n%s\nwant\n%s", got.code, got.stderr, got.stdout, want)
		}
		for _, path := range []string{config, state, cache} {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("after --purge %s is still there (%v)", path, err)
			}
		}
		if record := readFile(t, m.record); record != "StopTray\nRemoveAutostart\nRemoveAppRegistration\n" {
			t.Errorf("--purge did outside HOME: %q; want the Tray stopped, its sign-in entry and the app registration removed, once each", record)
		}
		if now, err := os.ReadFile(fakebell(t)); err != nil || !bytes.Equal(now, program) {
			t.Errorf("the program was touched (%v)", err)
		}

		// When an Agent's Hooks can't be removed, AgentBell's own files stay: the log says what
		// went wrong, and the settings are there for the next try.
		m = newMachine(t, []*setuptest.Fake{one, two})
		m.run(t, "setup", "--all", "--yes")
		config, state, _ = ownFiles(m.home)
		writeFile(t, config, "{}\n")
		writeFile(t, m.path(one.File), `{"hooks": [`)
		got = m.run(t, "uninstall", "--all", "--yes", "--purge")
		if got.code != 3 || !strings.Contains(got.stderr, "(E_PARSE)") || !strings.Contains(got.stderr, "settings, log and cache are kept") || strings.Contains(got.stdout, "Deleted") {
			t.Errorf("uninstall --purge with a broken file: exit %d, stdout %q, stderr %q; want 3 and AgentBell's own files kept", got.code, got.stdout, got.stderr)
		}
		if readFile(t, config) == "" || readFile(t, filepath.Join(state, "agentbell.log")) == "" || readFile(t, m.record) != "" {
			t.Error("uninstall --purge with a broken file deleted AgentBell's own files, or the app registration")
		}
	})

	t.Run("SPEC-Setup-001-AC-26 uninstall with nothing to remove", func(t *testing.T) {
		m := newMachine(t, []*setuptest.Fake{fakeJSON(), fakeTOML()})
		got := m.run(t, "uninstall", "--all", "--yes")
		if want := "Nothing to remove.\n" + readmePointer; got.code != 0 || got.stdout != want || got.stderr != "" {
			t.Errorf("uninstall --all: exit %d, stderr %q, stdout %q; want 0, nothing and %q", got.code, got.stderr, got.stdout, want)
		}
	})

	t.Run("SPEC-Setup-001-AC-41 the log has a record for each Agent and nothing of its files", func(t *testing.T) {
		one, two := fakeJSON(), fakeTOML()
		broken := &setuptest.Fake{ID: "fake-broken", Name: "Fake Broken", Format: edit.FormatJSON, Argv: true, File: ".fake-broken/settings.json"}
		m := newMachine(t, []*setuptest.Fake{one, two, broken})
		writeFile(t, m.path(one.File), userSettings)
		writeFile(t, m.path(broken.File), `{"key": "API_KEY_SECRET_123", "hooks": [`)
		m.run(t, "setup", "--all", "--yes")
		// An older AgentBell's Hook, for the second run to bring up to date.
		writeFile(t, m.path(two.File), "# >>> agentbell >>>\nstop-command = \"agentbell notify --agent fake-toml\"\n# <<< agentbell <<<\n")
		m.run(t, "setup", "--all", "--yes")
		want := []string{
			"level=info cmd=setup agent=fake-json event= outcome=installed code=",
			"level=info cmd=setup agent=fake-toml event= outcome=installed code=",
			"level=error cmd=setup agent=fake-broken event= outcome=failed code=E_PARSE",
			"level=error cmd=setup agent= event= outcome=error code=E_SETUP_PARTIAL",
			"level=info cmd=setup agent=fake-json event= outcome=up-to-date code=",
			"level=info cmd=setup agent=fake-toml event= outcome=updated code=",
			"level=error cmd=setup agent=fake-broken event= outcome=failed code=E_PARSE",
			"level=error cmd=setup agent= event= outcome=error code=E_SETUP_PARTIAL",
		}
		if got := records(m.home, "setup"); !slices.Equal(got, want) {
			t.Errorf("the log has\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
		if log := readFile(t, logFile(m.home)); strings.Contains(log, "API_KEY_SECRET_123") || strings.Contains(log, "opus") {
			t.Errorf("the log shows what a file holds:\n%s", log)
		}
	})
}

func TestSetupText(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-48 the dry run, the results and uninstall with marks", func(t *testing.T) {
		one, two := fakeJSON(), fakeTOML()
		// agentbell is on PATH, as the TOML fake's shell-line Hook needs it: nothing on stderr.
		m := newMachine(t, []*setuptest.Fake{one, two}).onPath(t)
		writeFile(t, m.path(one.File), userSettings)
		writeFile(t, m.path(two.File), "model = \"o3\"\n")

		dry := m.run(t, "setup", "--dry-run", "--agents", "fake-json,fake-toml")
		want := "Dry run · nothing is written\n" +
			"Fake JSON\n  " + m.path(one.File) + "\n" +
			"    + Stop hook: notify --agent fake-json --event done\n" +
			"    + Notification hook: notify --agent fake-json --event waiting\n" +
			"    + StopFailure hook: notify --agent fake-json --event error\n" +
			"    backup → " + m.path(one.File) + edit.BackupSuffix + "\n" +
			"Fake TOML\n  " + m.path(two.File) + "\n" +
			"    + the hooks: agentbell notify --agent fake-toml\n" +
			"    backup → " + m.path(two.File) + edit.BackupSuffix + "\n" +
			"✓ Fake JSON  installed\n✓ Fake TOML  installed\n"
		if dry.code != 0 || dry.stdout != want || dry.stderr != "" {
			t.Errorf("setup --dry-run: exit %d, stderr %q, stdout\n%s\nwant 0, nothing and\n%s", dry.code, dry.stderr, dry.stdout, want)
		}

		set := m.run(t, "setup", "--agents", "fake-json,fake-toml", "--yes")
		if set.code != 0 || set.stderr != "" || !strings.HasSuffix(set.stdout, "\n✓ Fake JSON  installed\n✓ Fake TOML  installed\n") ||
			strings.Contains(set.stdout, "Dry run") {
			t.Errorf("setup: exit %d, stderr %q, stdout\n%s\nwant both installed with ✓", set.code, set.stderr, set.stdout)
		}

		gone := m.run(t, "uninstall", "--all", "--yes")
		if gone.code != 0 || gone.stderr != "" || !strings.HasSuffix(gone.stdout, "\n✓ Fake JSON  removed\n✓ Fake TOML  removed\n"+readmePointer) ||
			!strings.Contains(gone.stdout, "    - ") {
			t.Errorf("uninstall: exit %d, stderr %q, stdout\n%s\nwant each change as - …, both removed with ✓, then the README pointer", gone.code, gone.stderr, gone.stdout)
		}
	})
}

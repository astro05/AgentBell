// SPDX-License-Identifier: MIT

package setup_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

// The settings of a user, with things in them that are none of AgentBell's business.
const userSettings = "{\n  \"model\": \"opus\",\n  \"env\": { \"API_KEY\": \"API_KEY_SECRET_123\" }\n}\n"

// state is what Check says of in on the box.
func (b box) state(in setup.Integration) setup.HookStatus {
	sys := setup.NewSystem("", b.home, func(string) string { return "" }, nil)
	return in.Check(context.Background(), sys, setup.HookCommand{Exe: b.program()})
}

func TestSetup(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-02 setup again writes nothing", func(t *testing.T) {
		fake := fakeJSON()
		b := newBox(t, fake)
		b.write(t, fake.File, []byte(userSettings))
		first := b.run(t, "setup", "--agents", "fake-json", "--yes")
		wantFirst := "Fake JSON\n  " + b.path(fake.File) + "\n" +
			"    + Stop hook: notify --agent fake-json --event done\n" +
			"    + Notification hook: notify --agent fake-json --event waiting\n" +
			"    + StopFailure hook: notify --agent fake-json --event error\n" +
			"    backup → " + b.path(fake.File) + ".agentbell.bak\n" +
			"✓ Fake JSON  installed\n"
		if first.exit != 0 || first.stdout != wantFirst || first.stderr != "" {
			t.Fatalf("the first setup: exit %d, stdout\n%s\nstderr %q; want 0,\n%s\nand nothing", first.exit, first.stdout, first.stderr, wantFirst)
		}
		if st := b.state(fake); st.State != setup.HookInstalled {
			t.Fatalf("after setup Check is %q; want installed", st.State)
		}
		installed := b.read(t, fake.File)
		if backup := b.read(t, fake.File+edit.BackupSuffix); string(backup) != userSettings {
			t.Errorf("the backup holds %q; want the file as it was", backup)
		}

		// Whatever setup tried to write now would fail: folders have its temporary files' names.
		b.blockWrites(t, fake.File)
		again := b.run(t, "setup", "--agents", "fake-json", "--yes")
		if again.exit != 0 || again.stdout != "✓ Fake JSON  up to date\n" || again.stderr != "" {
			t.Errorf("the second setup: exit %d, stdout %q, stderr %q; want 0 and %q", again.exit, again.stdout, again.stderr, "✓ Fake JSON  up to date\n")
		}
		if string(b.read(t, fake.File)) != string(installed) {
			t.Error("the second setup changed the file")
		}
		if got, want := b.files(t, fake.File), []string{"settings.json", "settings.json.agentbell.bak"}; !slices.Equal(got, want) {
			t.Errorf("the folder holds %q; want %q", got, want)
		}
		if want := []string{
			"level=info cmd=setup agent=fake-json event= outcome=installed code=",
			"level=info cmd=setup agent=fake-json event= outcome=up-to-date code=",
		}; !slices.Equal(again.log, want) {
			t.Errorf("the log has %q; want %q", again.log, want)
		}
	})

	t.Run("SPEC-Setup-001-AC-03 an outdated Hook is replaced, and nothing else changes", func(t *testing.T) {
		fake := fakeLine()
		b := newBox(t, fake)
		b.onPath = true
		// An older AgentBell wrote the flags the other way round.
		b.write(t, fake.File, []byte(`{
  "hooks": {
    "Stop": [
      {"command": "say done"},
      {"command": "agentbell notify --event done --agent fake-line"}
    ],
    "Notification": [
      {"command": "/old/place/agentbell notify --agent fake-line"}
    ]
  },
  "model": "opus"
}
`))
		if st := b.state(fake); st.State != setup.HookOutdated || st.Events[alert.EventDone] != setup.HookOutdated || st.Events[alert.EventError] != setup.HookAbsent {
			t.Fatalf("Check is %q, events %v; want outdated, with no Hook yet for error", st.State, st.Events)
		}
		got := b.run(t, "setup", "--agents", "fake-line", "--yes")
		if got.exit != 0 || !strings.HasSuffix(got.stdout, "✓ Fake Line  updated\n") || got.stderr != "" {
			t.Errorf("setup: exit %d, stdout %q, stderr %q; want 0 and the result updated", got.exit, got.stdout, got.stderr)
		}
		for _, line := range []string{"    ~ Stop hook: ", "    ~ Notification hook: ", "    + StopFailure hook: "} {
			if !strings.Contains(got.stdout, line) {
				t.Errorf("setup's summary has no line %q:\n%s", line, got.stdout)
			}
		}
		const want = `{
  "hooks": {
    "Stop": [
      {"command": "say done"},
      {
        "command": "agentbell notify --agent fake-line --event done"
      }
    ],
    "Notification": [
      {
        "command": "agentbell notify --agent fake-line --event waiting"
      }
    ],
    "StopFailure": [
      {
        "command": "agentbell notify --agent fake-line --event error"
      }
    ]
  },
  "model": "opus"
}
`
		if file := string(b.read(t, fake.File)); file != want {
			t.Errorf("after setup the file is\n%s\nwant\n%s", file, want)
		}
		if st := b.state(fake); st.State != setup.HookInstalled {
			t.Errorf("after setup Check is %q; want installed", st.State)
		}
	})

	t.Run("SPEC-Setup-001-AC-07 a file that can't be read fails its Agent, and the others go ahead", func(t *testing.T) {
		broken, fine := fakeJSON(), fakeLine()
		b := newBox(t, broken, fine)
		b.onPath = true
		b.write(t, broken.File, []byte(`{"hooks": [`))
		got := b.run(t, "setup", "--agents", "fake-json,fake-line", "--yes")
		wantErr := "agentbell: Fake JSON: can't read " + b.path(broken.File) + ": line 1, column 11; fix the file or remove it, then run the command again (E_PARSE)\n" +
			"agentbell: 1 of 2 agents failed (E_SETUP_PARTIAL)\n"
		if got.exit != 3 || got.stderr != wantErr {
			t.Errorf("setup: exit %d, stderr\n%s\nwant 3 and\n%s", got.exit, got.stderr, wantErr)
		}
		if !strings.HasSuffix(got.stdout, "✓ Fake Line  installed\n") || b.state(fine).State != setup.HookInstalled {
			t.Errorf("the other Agent: stdout %q, Check %q; want it installed", got.stdout, b.state(fine).State)
		}
		if file := b.read(t, broken.File); string(file) != `{"hooks": [` || len(b.files(t, broken.File)) != 1 {
			t.Errorf("the broken file holds %q, its folder %q; want it untouched and alone", file, b.files(t, broken.File))
		}
		if st := b.state(broken); st.State != setup.HookBlocked || st.Problem != "E_PARSE" {
			t.Errorf("Check of the broken file is %q, problem %q; want blocked, E_PARSE", st.State, st.Problem)
		}
		if want := []string{
			"level=error cmd=setup agent=fake-json event= outcome=failed code=E_PARSE",
			"level=info cmd=setup agent=fake-line event= outcome=installed code=",
			"level=error cmd=setup agent= event= outcome=error code=E_SETUP_PARTIAL",
		}; !slices.Equal(got.log, want) {
			t.Errorf("the log has %q; want %q", got.log, want)
		}
	})

	t.Run("SPEC-Setup-001-AC-08 a conflict fails the Agent and writes nothing", func(t *testing.T) {
		fake := fakeLine()
		fake.Conflict = `"notifications-command" is set to something else already; remove it to let AgentBell use it`
		b := newBox(t, fake)
		b.write(t, fake.File, []byte(userSettings))
		got := b.run(t, "setup", "--agents", "fake-line", "--yes")
		wantErr := "agentbell: Fake Line: " + b.path(fake.File) + ": " + fake.Conflict + " (E_CONFLICT)\n" +
			"agentbell: 1 of 1 agents failed (E_SETUP_PARTIAL)\n"
		if got.exit != 1 || got.stderr != wantErr || got.stdout != "" {
			t.Errorf("setup: exit %d, stdout %q, stderr\n%s\nwant 1, nothing and\n%s", got.exit, got.stdout, got.stderr, wantErr)
		}
		if file := b.read(t, fake.File); string(file) != userSettings || len(b.files(t, fake.File)) != 1 {
			t.Errorf("the file holds %q, its folder %q; want it untouched and alone", file, b.files(t, fake.File))
		}
	})

	t.Run("SPEC-Setup-001-AC-09 a file that changes after the plan is made is not written", func(t *testing.T) {
		fake := fakeJSON()
		b := newBox(t, fake)
		b.write(t, fake.File, []byte(userSettings))
		const theirs = "{\n  \"model\": \"sonnet\"\n}\n" // the Agent saves its settings meanwhile
		meddling := &afterPlan{Fake: fake, do: func() { b.write(t, fake.File, []byte(theirs)) }}
		b.fakes = []setup.Integration{meddling}
		got := b.run(t, "setup", "--agents", "fake-json", "--yes")
		wantErr := "agentbell: Fake JSON: " + b.path(fake.File) + ": the file changed while AgentBell was working; run the command again (E_FILE_CHANGED)\n" +
			"agentbell: 1 of 1 agents failed (E_SETUP_PARTIAL)\n"
		if got.exit != 1 || got.stderr != wantErr {
			t.Errorf("setup: exit %d, stderr\n%s\nwant 1 and\n%s", got.exit, got.stderr, wantErr)
		}
		if file := b.read(t, fake.File); string(file) != theirs || len(b.files(t, fake.File)) != 1 {
			t.Errorf("the file holds %q, its folder %q; want what the Agent wrote, and no backup or temporary file", file, b.files(t, fake.File))
		}
		// Setup again, on the file as it is now, works.
		b.fakes = []setup.Integration{fake}
		if again := b.run(t, "setup", "--agents", "fake-json", "--yes"); again.exit != 0 || b.state(fake).State != setup.HookInstalled {
			t.Errorf("setup again: exit %d, stderr %q, Check %q; want it installed", again.exit, again.stderr, b.state(fake).State)
		}
	})

	t.Run("SPEC-Setup-001-AC-62 a Hook by path replaces one by name and needs no PATH", func(t *testing.T) {
		fake := fakeLine()
		b := newBox(t, fake) // no agentbell on PATH
		const file = ".fake-line/settings.json"
		before := b.read(t, file)
		// Set up by an AgentBell that called itself by name, as every one did before D29.
		b.run(t, "setup", "--agents", "fake-line", "--yes")
		byName := b.read(t, file)

		b.goos = "linux"
		if doc := b.status(t); doc.Agents[0].Hook != "outdated" {
			t.Errorf("status of a Hook by name where Hooks go by path: %q; want outdated", doc.Agents[0].Hook)
		}
		got := b.run(t, "setup", "--agents", "fake-line", "--yes")
		path, _ := json.Marshal(b.program())
		byPath := b.read(t, file)
		if got.exit != 0 || got.stderr != "" || bytes.Equal(byPath, byName) || !bytes.Contains(byPath, path[1:len(path)-1]) {
			t.Errorf("setup: exit %d, stderr %q, the file\n%s\nwant 0, no warning, and the Hook calling %s", got.exit, got.stderr, byPath, path)
		}
		if doc := b.status(t); doc.Agents[0].Hook != "installed" || doc.Problems != 0 {
			t.Errorf("status after setup: hook %q, %d problems; want installed and none", doc.Agents[0].Hook, doc.Problems)
		}
		if got := b.run(t, "uninstall", "--agents", "fake-line", "--yes"); got.exit != 0 || !bytes.Equal(b.read(t, file), before) {
			t.Errorf("uninstall: exit %d, the file\n%s\nwant it as before the first setup\n%s", got.exit, b.read(t, file), before)
		}

		// A path that no shell word can hold: the Hook calls agentbell by name, and needs PATH.
		b.exe = filepath.Join(b.home, "o'neil", "agentbell")
		got = b.run(t, "setup", "--agents", "fake-line", "--yes")
		if !bytes.Equal(b.read(t, file), byName) || !strings.Contains(got.stderr, "E_NOT_ON_PATH") {
			t.Errorf("setup with a quote in the program's path: stderr %q, the file\n%s\nwant the warning and the Hook by name\n%s", got.stderr, b.read(t, file), byName)
		}
	})

	t.Run("SPEC-Setup-001-AC-18 a Hook that calls agentbell by name needs it on PATH", func(t *testing.T) {
		fake := fakeLine()
		b := newBox(t, fake) // no agentbell on PATH
		got := b.run(t, "setup", "--agents", "fake-line", "--yes")
		wantErr := "agentbell: warning: agentbell is not on PATH, so the hooks of Fake Line can't find it; add " + filepath.Dir(b.program()) + " to PATH (E_NOT_ON_PATH)\n"
		if got.exit != 0 || got.stderr != wantErr || b.state(fake).State != setup.HookInstalled {
			t.Errorf("setup: exit %d, stderr %q, Check %q; want 0, the warning %q, and installed", got.exit, got.stderr, b.state(fake).State, wantErr)
		}
		doc := b.status(t)
		if doc.AgentBell.OnPath || doc.Problems != 1 || doc.Agents[0].Problem != "E_NOT_ON_PATH" || doc.Agents[0].Hook != "installed" {
			t.Errorf("status: onPath %v, problems %d, the Agent's hook %q and problem %q; want false, 1, installed and E_NOT_ON_PATH",
				doc.AgentBell.OnPath, doc.Problems, doc.Agents[0].Hook, doc.Agents[0].Problem)
		}
		// With agentbell on PATH there is nothing to warn about, and an argv Hook never needs it.
		b.onPath = true
		if doc := b.status(t); !doc.AgentBell.OnPath || doc.Problems != 0 {
			t.Errorf("status with agentbell on PATH: onPath %v, problems %d; want true and 0", doc.AgentBell.OnPath, doc.Problems)
		}
		argv := fakeJSON()
		b = newBox(t, argv)
		if got := b.run(t, "setup", "--agents", "fake-json", "--yes"); got.exit != 0 || got.stderr != "" || b.status(t).Problems != 0 {
			t.Errorf("an argv Hook without agentbell on PATH: exit %d, stderr %q, %d problems; want 0, nothing, none", got.exit, got.stderr, b.status(t).Problems)
		}
	})

	t.Run("SPEC-Setup-001-AC-22 an Agent that runs another's Hooks gets none of its own, unless asked", func(t *testing.T) {
		claude := &setuptest.Fake{ID: "claude-code", Name: "Claude Code", Format: edit.FormatJSON, Argv: true, File: ".claude/settings.json"}
		grok := &setuptest.Fake{ID: "grok-build", Name: "Grok Build", Format: edit.FormatJSON, Argv: true, File: ".grok/hooks.json", Also: []string{"claude-code"}}
		b := newBox(t, claude, grok)
		got := b.run(t, "setup", "--agents", "claude-code,grok-build", "--yes")
		if got.exit != 0 || !strings.HasSuffix(got.stdout, "✓ Claude Code  installed\n· Grok Build   skipped: Grok Build already runs Claude Code's hooks; --include-overlaps adds its own hook too\n") {
			t.Errorf("setup: exit %d, stdout\n%s\nwant Claude Code installed and Grok Build skipped with the reason", got.exit, got.stdout)
		}
		if b.state(claude).State != setup.HookInstalled || b.read(t, grok.File) != nil {
			t.Errorf("Claude Code's Check is %q, Grok Build has a file: %v; want installed and none", b.state(claude).State, b.read(t, grok.File) != nil)
		}
		if want := "level=info cmd=setup agent=grok-build event= outcome=skipped-overlap code="; !slices.Contains(got.log, want) {
			t.Errorf("the log has %q; want a record %q", got.log, want)
		}
		// Grok Build alone, with Claude Code set up already: the same.
		if alone := b.run(t, "setup", "--agents", "grok-build", "--yes"); alone.exit != 0 || !strings.Contains(alone.stdout, "· Grok Build  skipped: ") {
			t.Errorf("Grok Build alone: exit %d, stdout %q; want it skipped", alone.exit, alone.stdout)
		}
		both := b.run(t, "setup", "--agents", "claude-code,grok-build", "--yes", "--include-overlaps")
		if both.exit != 0 || !strings.HasSuffix(both.stdout, "✓ Claude Code  up to date\n✓ Grok Build   installed\n") || b.state(grok).State != setup.HookInstalled {
			t.Errorf("with --include-overlaps: exit %d, stdout\n%s\nGrok Build's Check %q; want both set up", both.exit, both.stdout, b.state(grok).State)
		}
	})

	t.Run("SPEC-Setup-001-AC-22 skipping never leaves an Event without a Hook", func(t *testing.T) {
		agent := func(id string, also ...string) *setuptest.Fake {
			return &setuptest.Fake{ID: id, Name: "Agent " + id, Format: edit.FormatJSON, Argv: true, File: "." + id + "/hooks.json", Also: also}
		}
		// Two Agents that run each other's Hooks: the first keeps its own.
		one, two := agent("one", "two"), agent("two", "one")
		b := newBox(t, one, two)
		got := b.run(t, "setup", "--all", "--yes")
		if got.exit != 0 || b.state(one).State != setup.HookInstalled || b.read(t, two.File) != nil || !strings.Contains(got.stdout, "· Agent two  skipped: ") {
			t.Errorf("two Agents that run each other's Hooks: exit %d, stdout\n%s\nwant the first set up and the second skipped", got.exit, got.stdout)
		}
		// An Agent whose own setup fails covers nobody.
		broken, other := agent("broken"), agent("other", "broken")
		b = newBox(t, broken, other)
		b.write(t, broken.File, []byte(`{"hooks": [`))
		got = b.run(t, "setup", "--all", "--yes")
		if got.exit != 3 || b.state(other).State != setup.HookInstalled || strings.Contains(got.stdout, "skipped") {
			t.Errorf("an Agent that runs the Hooks of one that failed: exit %d, stdout\n%s\nstderr %q; want it set up itself", got.exit, got.stdout, got.stderr)
		}
	})

	t.Run("SPEC-Setup-001-AC-31 two setups at the same moment leave one whole file", func(t *testing.T) {
		fake := fakeJSON()
		b := newBox(t, fake)
		b.write(t, fake.File, []byte(userSettings))
		b.program() // made before the two start, not by them
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		meet := t.TempDir()
		outputs := make([]string, 2)
		var both sync.WaitGroup
		for i := range outputs {
			both.Go(func() {
				cmd := exec.CommandContext(ctx, os.Args[0])
				cmd.Env = append(os.Environ(), helperVar+"=setup", homeVar+"="+b.home, meetVar+"="+meet, configVar+"="+b.config)
				out, err := cmd.Output()
				if err != nil {
					t.Errorf("setup %d: %v", i+1, err)
				}
				outputs[i] = string(out)
			})
		}
		// Both have read the file and planned on it: now they write.
		for ready := 0; ready < len(outputs); {
			if ctx.Err() != nil {
				t.Fatal("the two setups never got as far as their plans")
			}
			time.Sleep(5 * time.Millisecond)
			found, _ := filepath.Glob(filepath.Join(meet, "ready-*"))
			ready = len(found)
		}
		if err := os.WriteFile(filepath.Join(meet, "go"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		both.Wait()
		for i, out := range outputs {
			exit, rest, _ := strings.Cut(out, "\n")
			ok := exit == "0" && (strings.HasSuffix(rest, "✓ Fake JSON  installed\n") || strings.HasSuffix(rest, "✓ Fake JSON  up to date\n"))
			lost := exit == "1" && strings.Contains(rest, "(E_FILE_CHANGED)") // the other one was first
			if !ok && !lost {
				t.Errorf("setup %d ended with exit %s and\n%s\nwant installed, up to date, or E_FILE_CHANGED", i+1, exit, rest)
			}
		}
		var file struct {
			Hooks map[string][]json.RawMessage `json:"hooks"`
		}
		if err := json.Unmarshal(b.read(t, fake.File), &file); err != nil {
			t.Fatalf("the file can't be read after the two setups: %v", err)
		}
		for _, list := range []string{"Stop", "Notification", "StopFailure"} {
			if n := len(file.Hooks[list]); n != 1 {
				t.Errorf("the file has %d entries in %s; want one", n, list)
			}
		}
		if st := b.state(fake); st.State != setup.HookInstalled {
			t.Errorf("after the two setups Check is %q; want installed", st.State)
		}
		if got, want := b.files(t, fake.File), []string{"settings.json", "settings.json.agentbell.bak"}; !slices.Equal(got, want) || string(b.read(t, fake.File+edit.BackupSuffix)) != userSettings {
			t.Errorf("the folder holds %q, the backup %q; want %q and the file as it was", got, b.read(t, fake.File+edit.BackupSuffix), want)
		}
	})

	t.Run("SPEC-Setup-001-AC-32 a home folder with a space and letters outside ASCII", func(t *testing.T) {
		argv, line := fakeJSON(), fakeLine()
		b := newBox(t, argv, line)
		b.home = filepath.Join(b.home, "José Núñez")
		b.onPath = true
		for _, f := range []*setuptest.Fake{argv, line} {
			b.write(t, f.File, []byte(userSettings))
		}
		if got := b.run(t, "setup", "--all", "--yes"); got.exit != 0 || got.stderr != "" {
			t.Fatalf("setup: exit %d, stderr %q", got.exit, got.stderr)
		}
		var file struct {
			Hooks map[string][]struct {
				Command string   `json:"command"`
				Args    []string `json:"args"`
			} `json:"hooks"`
		}
		if err := json.Unmarshal(b.read(t, argv.File), &file); err != nil {
			t.Fatal(err)
		}
		wantArgs := []string{"notify", "--agent", "fake-json", "--event", "done"}
		if stop := file.Hooks["Stop"]; len(stop) != 1 || stop[0].Command != b.program() || !slices.Equal(stop[0].Args, wantArgs) {
			t.Errorf("the Stop Hook is %+v; want the program %q as one element, and %q", stop, b.program(), wantArgs)
		}
		if got := b.run(t, "uninstall", "--all", "--yes"); got.exit != 0 || got.stderr != "" {
			t.Fatalf("uninstall: exit %d, stderr %q", got.exit, got.stderr)
		}
		for _, f := range []*setuptest.Fake{argv, line} {
			if file := b.read(t, f.File); string(file) != userSettings || len(b.files(t, f.File)) != 1 {
				t.Errorf("%s: after uninstall the file holds %q, its folder %q; want it as it was and alone", f.ID, file, b.files(t, f.File))
			}
		}
	})
}

// afterPlan is a Fake that does something once Setup has planned its changes: Remove is the last
// thing Setup asks an Integration before it writes.
type afterPlan struct {
	*setuptest.Fake
	do func()
}

func (a *afterPlan) Remove(ctx context.Context, sys setup.System) ([]edit.Change, error) {
	changes, err := a.Fake.Remove(ctx, sys)
	a.do()
	return changes, err
}

// statusDoc is what the tests read of `status --json`.
type statusDoc struct {
	SchemaVersion int `json:"schemaVersion"`
	AgentBell     struct {
		Version    string `json:"version"`
		Executable string `json:"executable"`
		OnPath     bool   `json:"onPath"`
	} `json:"agentbell"`
	Agents []struct {
		ID      string            `json:"id"`
		Hook    string            `json:"hook"`
		Events  map[string]string `json:"events"`
		Files   []string          `json:"files"`
		Problem string            `json:"problem"`
	} `json:"agents"`
	Problems int `json:"problems"`
}

// status runs `agentbell status --json` in the box.
func (b box) status(t *testing.T) statusDoc {
	t.Helper()
	got := b.run(t, "status", "--json")
	var doc statusDoc
	if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil || got.exit != 0 || got.stderr != "" {
		t.Fatalf("status --json: exit %d, stderr %q, %v:\n%s", got.exit, got.stderr, err, got.stdout)
	}
	return doc
}

func TestSetupTextStyle(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-48 setup and uninstall with colour: marks, bold names, padding, notes", func(t *testing.T) {
		json := fakeJSON()
		long := &setuptest.Fake{ID: "fake-long", Name: "Fake Longer Name", Format: edit.FormatJSON, Argv: true, File: ".fake-long/settings.json",
			Note: "Restart Fake Longer Name to load the hook."}
		other := &setuptest.Fake{ID: "fake-other", Name: "Fake Other", Format: edit.FormatJSON, Argv: true, File: ".fake-other/settings.json"}
		b := newBox(t, json, long, other)
		b.width, b.color = 100, true

		set := b.run(t, "setup", "--agents", "fake-json,fake-long", "--yes")
		for _, want := range []string{
			"\x1b[1mFake JSON\x1b[0m\n",
			"    \x1b[32m+\x1b[0m Stop hook: notify --agent fake-json --event done\n",
			"\x1b[32m✓\x1b[0m Fake JSON         installed\n",
			"\x1b[32m✓\x1b[0m Fake Longer Name  installed\n  \x1b[33m!\x1b[0m Restart Fake Longer Name to load the hook.\n",
		} {
			if set.exit != 0 || !strings.Contains(set.stdout, want) {
				t.Errorf("setup: exit %d, stdout lacks %q:\n%q", set.exit, want, set.stdout)
			}
		}

		gone := b.run(t, "uninstall", "--agents", "fake-json,fake-long,fake-other", "--yes")
		for _, want := range []string{
			"    \x1b[31m-\x1b[0m Stop hook",
			"\x1b[32m✓\x1b[0m Fake JSON         removed\n",
			"\x1b[2m·\x1b[0m Fake Other        nothing to remove\n",
		} {
			if gone.exit != 0 || !strings.Contains(gone.stdout, want) {
				t.Errorf("uninstall: exit %d, stdout lacks %q:\n%q", gone.exit, want, gone.stdout)
			}
		}
	})
}

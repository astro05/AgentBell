// SPDX-License-Identifier: MIT

package integrations_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

// put writes the files of a test's home folder, given below it with slashes.
func put(t *testing.T, home string, files map[string][]byte) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(home, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// applied writes changes as Setup does.
func applied(t *testing.T, changes []edit.Change) {
	t.Helper()
	for _, r := range edit.Apply(changes, edit.ApplyOptions{}) {
		if r.Err != nil {
			t.Fatalf("%s: %v", r.Path, r.Err)
		}
	}
}

func TestCodex(t *testing.T) {
	codex := integration(t, "codex")
	ctx := context.Background()
	const hooksJSON, configTOML = ".codex/hooks.json", ".codex/config.toml"

	t.Run("SPEC-Integrations-001-AC-09 Codex's hooks.json, or config.toml where the user's hooks are", func(t *testing.T) {
		untrusted := []string{setuptest.CheckNeedsTrust} // nothing trusts AgentBell's hooks in these homes
		for _, fx := range []setuptest.Fixture{
			{Name: "no files", WantChecks: untrusted},
			{Name: "the user's hooks.json", Files: map[string][]byte{hooksJSON: testdata(t, "codex/user-hooks.json")}, WantChecks: untrusted},
			{Name: "the user's hooks in config.toml", Files: map[string][]byte{configTOML: testdata(t, "codex/user-config.toml")}, WantChecks: untrusted},
			{Name: "another home folder", Files: map[string][]byte{"cx/hooks.json": testdata(t, "codex/user-hooks.json")}, Env: map[string]string{"CODEX_HOME": "$HOME/cx"}, WantChecks: untrusted},
			{Name: "broken hooks.json", Files: map[string][]byte{hooksJSON: testdata(t, "codex/broken.json")}, WantChecks: []string{setuptest.CheckBroken}},
			{Name: "broken config.toml", Files: map[string][]byte{configTOML: testdata(t, "codex/broken.toml")}, WantChecks: []string{setuptest.CheckBroken}},
		} {
			t.Run(fx.Name, func(t *testing.T) { setuptest.Run(t, codex, fx) })
		}
		cmd := setup.HookCommand{Exe: goldenExe}
		wantSummary := []string{
			"add Stop hook: notify --agent codex --event done",
			"add PermissionRequest hook: notify --agent codex --event waiting",
			"add UserPromptSubmit hook: notify --agent codex --event running",
			"add PreToolUse hook: notify --agent codex --event running",
		}

		// What setup makes of the user's hooks.json, to the byte.
		home := t.TempDir()
		put(t, home, map[string][]byte{hooksJSON: testdata(t, "codex/user-hooks.json")})
		changes, err := codex.Install(ctx, system(home, nil), cmd)
		if err != nil || len(changes) != 1 || changes[0].Path != filepath.Join(home, ".codex", "hooks.json") || !slices.Equal(changes[0].Summary, wantSummary) {
			t.Fatalf("Install: %v, changes %+v; want one change of hooks.json, summed up as %q", err, changes, wantSummary)
		}
		golden(t, "codex/after-user-hooks.json", changes[0].After)

		// The user's hooks are in config.toml: AgentBell's block goes there, and no hooks.json is made.
		home = t.TempDir()
		put(t, home, map[string][]byte{configTOML: testdata(t, "codex/user-config.toml")})
		changes, err = codex.Install(ctx, system(home, nil), cmd)
		if err != nil || len(changes) != 1 || changes[0].Path != filepath.Join(home, ".codex", "config.toml") || changes[0].Format != edit.FormatTOML || !slices.Equal(changes[0].Summary, wantSummary) {
			t.Fatalf("Install: %v, changes %+v; want one change of config.toml", err, changes)
		}
		golden(t, "codex/after-user-config.toml", changes[0].After)

		// Codex's trust records in config.toml are no hooks of the user's: hooks.json stays the file (Q3).
		home = t.TempDir()
		put(t, home, map[string][]byte{configTOML: []byte("[features]\nhooks = true\n\n[hooks.state.\"/x/hooks.json:stop:0:0\"]\ntrusted_hash = \"sha256:aa\"\n")})
		if changes, err := codex.Install(ctx, system(home, nil), cmd); err != nil || len(changes) != 1 || filepath.Base(changes[0].Path) != "hooks.json" {
			t.Errorf("Install with only trust records in config.toml: %v, changes %+v; want hooks.json", err, changes)
		}

		// The user's hooks moved to config.toml after setup: AgentBell's follow, out of hooks.json.
		home = t.TempDir()
		put(t, home, map[string][]byte{hooksJSON: testdata(t, "codex/user-hooks.json")})
		sys := system(home, nil)
		first, err := codex.Install(ctx, sys, cmd)
		if err != nil {
			t.Fatal(err)
		}
		applied(t, first)
		put(t, home, map[string][]byte{configTOML: testdata(t, "codex/user-config.toml")})
		if st := codex.Check(ctx, sys, cmd); st.State != setup.HookOutdated {
			t.Errorf("AgentBell's hooks in hooks.json while the user's are in config.toml: Check is %q; want outdated", st.State)
		}
		moved, err := codex.Install(ctx, sys, cmd)
		if err != nil || len(moved) != 2 || filepath.Base(moved[0].Path) != "hooks.json" || filepath.Base(moved[1].Path) != "config.toml" {
			t.Fatalf("Install after the move: %v, changes %+v; want AgentBell's hooks out of hooks.json and into config.toml", err, moved)
		}
		applied(t, moved)
		if got, _ := os.ReadFile(filepath.Join(home, ".codex", "hooks.json")); strings.Contains(string(got), "agentbell") {
			t.Errorf("hooks.json still holds AgentBell's hooks:\n%s", got)
		}
		if st := codex.Check(ctx, sys, cmd); st.State != setup.HookNeedsTrust || !slices.Equal(st.Files, []string{filepath.Join(home, ".codex", "config.toml")}) {
			t.Errorf("after the move Check is %q in %q; want needs-trust in config.toml", st.State, st.Files)
		}

		// Codex writes its trust records after the last table it sees: inside the block that ends the
		// file. They are the user's: Check counts them, and setup keeps them when it updates or
		// removes the block (Q6). AgentBell's Stop group is the second of config.toml's list.
		cfgPath := filepath.Join(home, ".codex", "config.toml")
		records := "\n[hooks.state.'" + cfgPath + ":stop:1:0']\ntrusted_hash = \"sha256:02\"\n\n" +
			"[hooks.state.'" + cfgPath + ":permission_request:0:0']\ntrusted_hash = \"sha256:03\"\n\n" +
			"[hooks.state.'" + cfgPath + ":user_prompt_submit:0:0']\ntrusted_hash = \"sha256:04\"\n\n" +
			"[hooks.state.'" + cfgPath + ":pre_tool_use:0:0']\ntrusted_hash = \"sha256:05\"\n"
		installed, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		withRecords := strings.Replace(string(installed), "# <<< agentbell <<<", strings.TrimPrefix(records, "\n")+"# <<< agentbell <<<", 1)
		put(t, home, map[string][]byte{configTOML: []byte(withRecords)})
		if st := codex.Check(ctx, sys, cmd); st.State != setup.HookInstalled {
			t.Errorf("with Codex's trust records in the block Check is %q; want installed", st.State)
		}
		if again, err := codex.Install(ctx, sys, cmd); err != nil || len(again) != 0 {
			t.Errorf("Install with Codex's trust records in the block: %v, %d changes; want none", err, len(again))
		}
		// An older block is replaced, and the records end up after it.
		put(t, home, map[string][]byte{configTOML: []byte(strings.Replace(withRecords, "--event waiting", "--event waiting --old", 1))})
		if st := codex.Check(ctx, sys, cmd); st.State != setup.HookOutdated {
			t.Errorf("with an older block Check is %q; want outdated", st.State)
		}
		updated, err := codex.Install(ctx, sys, cmd)
		if err != nil || len(updated) != 1 || string(updated[0].After) != string(installed)+strings.TrimPrefix(records, "\n") {
			t.Fatalf("Install over an older block: %v, changes %+v; want the block as new and the records after it", err, updated)
		}
		applied(t, updated)
		if st := codex.Check(ctx, sys, cmd); st.State != setup.HookInstalled {
			t.Errorf("after the update Check is %q; want installed, the records kept", st.State)
		}
		put(t, home, map[string][]byte{configTOML: []byte(withRecords)})
		gone, err := codex.Remove(ctx, sys)
		want := string(testdata(t, "codex/user-config.toml")) + strings.TrimPrefix(records, "\n")
		if err != nil || len(gone) != 1 || string(gone[0].After) != want {
			t.Fatalf("Remove with Codex's trust records in the block: %v, changes %+v; want the block out and the records kept:\n%s", err, gone, want)
		}

		// A block left in config.toml while hooks.json is the file: Check names both files, and setup
		// moves the block (Q6).
		home = t.TempDir()
		sys = system(home, nil)
		const stale = "model = \"o3\"\n\n# >>> agentbell >>>\n[[hooks.Stop]]\n[[hooks.Stop.hooks]]\ntype = \"command\"\ncommand = \"agentbell notify --agent codex --event done\"\nasync = true\n# <<< agentbell <<<\n"
		put(t, home, map[string][]byte{hooksJSON: testdata(t, "codex/user-hooks.json"), configTOML: []byte(stale)})
		jsonPath, tomlPath := filepath.Join(home, ".codex", "hooks.json"), filepath.Join(home, ".codex", "config.toml")
		if st := codex.Check(ctx, sys, cmd); st.State != setup.HookOutdated || !slices.Equal(st.Files, []string{jsonPath, tomlPath}) {
			t.Errorf("with a block left in config.toml Check is %q in %q; want outdated in both files", st.State, st.Files)
		}
		back, err := codex.Install(ctx, sys, cmd)
		if err != nil || len(back) != 2 || back[0].Path != jsonPath || back[1].Path != tomlPath || string(back[1].After) != "model = \"o3\"\n" {
			t.Fatalf("Install with a block left in config.toml: %v, changes %+v; want hooks.json added to and the block taken out", err, back)
		}
		applied(t, back)
		if st := codex.Check(ctx, sys, cmd); st.State != setup.HookNeedsTrust || !slices.Equal(st.Files, []string{jsonPath}) {
			t.Errorf("after the move Check is %q in %q; want needs-trust in hooks.json alone", st.State, st.Files)
		}

		// A config.toml that can't be read stops setup but not uninstall: the block's lines go (Q6).
		home = t.TempDir()
		broken := testdata(t, "codex/broken.toml")
		put(t, home, map[string][]byte{configTOML: append(slices.Clone(broken), "\n# >>> agentbell >>>\n[[hooks.Stop]]\n# <<< agentbell <<<\n"...)})
		if _, err := codex.Install(ctx, system(home, nil), cmd); err == nil {
			t.Error("Install with a broken config.toml succeeded; want E_PARSE")
		}
		if gone, err := codex.Remove(ctx, system(home, nil)); err != nil || len(gone) != 1 || string(gone[0].After) != string(broken) {
			t.Errorf("Remove with a broken config.toml: %v, changes %+v; want the block out and the rest as it was", err, gone)
		}

		// CRLF: the block gets the file's line endings, and uninstall gives the file back to the byte.
		home = t.TempDir()
		sys = system(home, nil)
		crlf := strings.ReplaceAll(string(testdata(t, "codex/user-config.toml")), "\n", "\r\n")
		put(t, home, map[string][]byte{configTOML: []byte(crlf)})
		changes, err = codex.Install(ctx, sys, cmd)
		if err != nil || len(changes) != 1 || strings.Count(string(changes[0].After), "\n") != strings.Count(string(changes[0].After), "\r\n") {
			t.Fatalf("Install into a CRLF config.toml: %v, changes %+v; want CRLF throughout", err, changes)
		}
		applied(t, changes)
		if gone, err := codex.Remove(ctx, sys); err != nil || len(gone) != 1 || string(gone[0].After) != crlf {
			t.Errorf("Remove from a CRLF config.toml: %v, changes %+v; want the file as it was", err, gone)
		}

		// No final line break, and Codex's records in the block: the update and uninstall keep the
		// file readable, and the records stay.
		home = t.TempDir()
		sys = system(home, nil)
		cfgPath = filepath.Join(home, ".codex", "config.toml")
		const noBreak = "[[hooks.Stop]]\n[[hooks.Stop.hooks]]\ntype = \"command\"\ncommand = \"say done\""
		put(t, home, map[string][]byte{configTOML: []byte(noBreak)})
		changes, err = codex.Install(ctx, sys, cmd)
		if err != nil {
			t.Fatal(err)
		}
		inBlock := "[hooks.state.'" + cfgPath + ":stop:1:0']\ntrusted_hash = \"sha256:02\"\n"
		trusted := strings.Replace(string(changes[0].After), "# <<< agentbell <<<", inBlock+"# <<< agentbell <<<", 1)
		put(t, home, map[string][]byte{configTOML: []byte(strings.Replace(trusted, "--event waiting", "--event waiting --old", 1))})
		updated, err = codex.Install(ctx, sys, cmd)
		if err != nil || len(updated) != 1 {
			t.Fatalf("Install over an older block in a file without a final line break: %v, changes %+v", err, updated)
		}
		applied(t, updated)
		if st := codex.Check(ctx, sys, cmd); st.State != setup.HookNeedsTrust || !slices.Equal(st.Files, []string{cfgPath}) {
			t.Errorf("after the update Check is %q in %q; want needs-trust in config.toml (PermissionRequest has no record)", st.State, st.Files)
		}
		gone, err = codex.Remove(ctx, sys)
		if err != nil || len(gone) != 1 || string(gone[0].After) != noBreak+"\n"+inBlock {
			t.Fatalf("Remove: %v, changes %+v; want the user's lines, a line break and the record", err, gone)
		}
		if err := edit.CheckTOML(gone[0].After); err != nil {
			t.Errorf("Remove left config.toml unreadable: %v", err)
		}

		// Hooks written inline under [hooks] leave no room for AgentBell's tables: E_CONFLICT (§4.2).
		home = t.TempDir()
		put(t, home, map[string][]byte{configTOML: []byte("[hooks]\nStop = [{ hooks = [{ type = \"command\", command = \"say done\" }] }]\n")})
		var e *edit.Error
		if _, err := codex.Install(ctx, system(home, nil), cmd); !errors.As(err, &e) || e.Code != edit.CodeConflict {
			t.Errorf("Install with inline hooks in config.toml: %v; want E_CONFLICT", err)
		}

		// Any key under hooks but hooks.state is a hook of the user's (Q6).
		home = t.TempDir()
		put(t, home, map[string][]byte{configTOML: []byte("[[hooks.SomeEventOfLater]]\n[[hooks.SomeEventOfLater.hooks]]\ntype = \"command\"\ncommand = \"say\"\n")})
		if changes, err := codex.Install(ctx, system(home, nil), cmd); err != nil || len(changes) != 1 || filepath.Base(changes[0].Path) != "config.toml" {
			t.Errorf("Install with hooks of an event AgentBell doesn't know: %v, changes %+v; want config.toml", err, changes)
		}

		// Detect: codex on PATH, with its version, or its folder.
		if d := codex.Detect(ctx, system(t.TempDir(), nil, "codex")); !d.Installed || d.Version != "9.9.9 (codex --version)" {
			t.Errorf("Detect with codex on PATH: %+v; want installed with its version", d)
		}
		home = t.TempDir()
		put(t, home, map[string][]byte{"cx/hooks.json": []byte("{}\n")})
		if d := codex.Detect(ctx, system(home, map[string]string{"CODEX_HOME": filepath.Join(home, "cx")})); !d.Installed {
			t.Errorf("Detect with CODEX_HOME's folder: %+v; want installed", d)
		}
		if d := codex.Detect(ctx, system(t.TempDir(), nil)); d.Installed {
			t.Errorf("Detect without Codex: %+v; want not installed", d)
		}
	})

	t.Run("SPEC-Integrations-001-AC-10 Codex's trust of the hooks, its own notifications, and a command that never changes", func(t *testing.T) {
		home := t.TempDir()
		put(t, home, map[string][]byte{hooksJSON: testdata(t, "codex/user-hooks.json")})
		sys := system(home, nil)
		cmd := setup.HookCommand{Exe: goldenExe}
		changes, err := codex.Install(ctx, sys, cmd)
		if err != nil {
			t.Fatal(err)
		}
		applied(t, changes)
		st := codex.Check(ctx, sys, cmd)
		if st.State != setup.HookNeedsTrust || !slices.Equal(st.Notes, []string{"Trust the hook once in Codex: run /hooks"}) {
			t.Errorf("with no trust record Check is %q with notes %q; want needs-trust and the note", st.State, st.Notes)
		}

		// Codex's records: the user's Stop group is the first, AgentBell's the second.
		file := filepath.Join(home, ".codex", "hooks.json")
		trust := func(lines ...string) {
			t.Helper()
			put(t, home, map[string][]byte{configTOML: []byte(strings.Join(lines, "\n") + "\n")})
		}
		record := func(key, hash string) string {
			return "[hooks.state.'" + key + "']\ntrusted_hash = \"" + hash + "\"\n"
		}
		trust(record(file+":stop:0:0", "sha256:01"), record(file+":stop:1:0", "sha256:02"), record(file+":permission_request:0:0", "sha256:03"), record(file+":user_prompt_submit:0:0", "sha256:04"), record(file+":pre_tool_use:0:0", "sha256:05"))
		if st := codex.Check(ctx, sys, cmd); st.State != setup.HookInstalled || len(st.Notes) != 0 {
			t.Errorf("with both hooks trusted Check is %q with notes %q; want installed and no note", st.State, st.Notes)
		}
		trust(record(file+":stop:0:0", "sha256:01"), record(file+":permission_request:0:0", "sha256:03"), record(file+":user_prompt_submit:0:0", "sha256:04"), record(file+":pre_tool_use:0:0", "sha256:05"))
		if st := codex.Check(ctx, sys, cmd); st.State != setup.HookNeedsTrust {
			t.Errorf("with only the user's Stop hook trusted Check is %q; want needs-trust", st.State)
		}
		trust(record(file+":stop:1:0", ""), record(file+":permission_request:0:0", "sha256:03"), record(file+":user_prompt_submit:0:0", "sha256:04"), record(file+":pre_tool_use:0:0", "sha256:05"))
		if st := codex.Check(ctx, sys, cmd); st.State != setup.HookNeedsTrust {
			t.Errorf("with an empty hash Check is %q; want needs-trust", st.State)
		}
		// On Windows Codex may write the path with \\?\ and in another case.
		windows := sys
		windows.GOOS = "windows"
		odd := `\\?\` + strings.ToUpper(file)
		trust(record(odd+":stop:1:0", "sha256:02"), record(odd+":permission_request:0:0", "sha256:03"), record(odd+":user_prompt_submit:0:0", "sha256:04"), record(odd+":pre_tool_use:0:0", "sha256:05"))
		if st := codex.Check(ctx, windows, cmd); st.State != setup.HookInstalled {
			t.Errorf("with the records' paths as Codex writes them on Windows Check is %q; want installed", st.State)
		}
		// A linked ~/.codex: Codex writes the path it resolved, the same file (Q6).
		linked := filepath.Join(t.TempDir(), "linked-codex")
		if err := os.Symlink(filepath.Join(home, ".codex"), linked); err != nil {
			t.Logf("no link on this machine (%v): the linked path is not tested", err)
		} else {
			via := filepath.Join(linked, "hooks.json")
			trust(record(via+":stop:1:0", "sha256:02"), record(via+":permission_request:0:0", "sha256:03"), record(via+":user_prompt_submit:0:0", "sha256:04"), record(via+":pre_tool_use:0:0", "sha256:05"))
			if st := codex.Check(ctx, sys, cmd); st.State != setup.HookInstalled {
				t.Errorf("with the records' paths through a link Check is %q; want installed", st.State)
			}
		}

		// tui.notifications is on unless it is false or an empty list (Q5).
		for _, tc := range []struct {
			config string // "": no config.toml
			want   []string
		}{
			{"", []string{"Codex tui.notifications"}},
			{"model = \"gpt-5.5\"\n", []string{"Codex tui.notifications"}},
			{"[tui]\nnotifications = true\n", []string{"Codex tui.notifications"}},
			{"[tui]\nnotifications = [\"agent-turn-complete\"]\n", []string{"Codex tui.notifications"}},
			{"[tui]\nnotifications = false\n", nil},
			{"[tui]\nnotifications = []\n", nil},
		} {
			if err := os.Remove(filepath.Join(home, ".codex", "config.toml")); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if tc.config != "" {
				put(t, home, map[string][]byte{configTOML: []byte(tc.config)})
			}
			if got := codex.OwnNotifications(ctx, sys); !slices.Equal(got, tc.want) {
				t.Errorf("config.toml %q: OwnNotifications is %q; want %q", tc.config, got, tc.want)
			}
		}
		if got := codex.OwnNotifications(ctx, system(t.TempDir(), nil)); got != nil {
			t.Errorf("without Codex OwnNotifications is %q; want none", got)
		}
		if got := codex.OwnNotifications(ctx, system(t.TempDir(), nil, "codex")); !slices.Equal(got, []string{"Codex tui.notifications"}) {
			t.Errorf("with codex on PATH and no folder yet OwnNotifications is %q; want its default, on", got)
		}

		// The hook line holds no path: another agentbell, after an upgrade, changes nothing (EC-04).
		other := setup.HookCommand{Exe: filepath.Join(t.TempDir(), "agentbell 1.1")}
		if again, err := codex.Install(ctx, sys, other); err != nil || len(again) != 0 {
			t.Errorf("Install with another program: %v, %d changes; want none, the hooks stay trusted", err, len(again))
		}
		if a, b := codex.Check(ctx, sys, other), codex.Check(ctx, sys, cmd); a.State != b.State || a.State == setup.HookOutdated {
			t.Errorf("Check with another program is %q, with the first %q; want the same, and not outdated", a.State, b.State)
		}

		// Codex's hook calls: the Event from the Hook, the session from the payload.
		in := alert.HookInput{Event: alert.EventWaiting, Payload: testdata(t, "codex/payloads/permission-request.json")}
		if got, ok := noFolder(codex.Map(in)); !ok || got != (alert.Mapped{Event: alert.EventWaiting, Session: "cx-1"}) {
			t.Errorf("Map of a PermissionRequest gives %+v, %v; want waiting in session cx-1", got, ok)
		}
	})
}

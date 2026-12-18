// SPDX-License-Identifier: MIT

package integrations_test

import (
	"context"
	"encoding/json"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/integrations"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

// -update writes the golden files anew from what the Integrations produce; read the diff.
var update = flag.Bool("update", false, "rewrite the golden files")

// The program of the Hooks in golden files: a path with a space and a letter outside ASCII.
const goldenExe = "/opt/agent bell é/agentbell"

// integration returns the Integration of the catalogue called id.
func integration(t *testing.T, id string) setup.Integration {
	t.Helper()
	for _, in := range integrations.All() {
		if in.AgentID() == id {
			return in
		}
	}
	t.Fatalf("the catalogue has no Agent %q", id)
	return nil
}

// testdata reads a file of an Agent's test data.
func testdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// system is a System for home in which nothing is on PATH but the programs named.
func system(home string, env map[string]string, onPath ...string) setup.System {
	sys := setup.NewSystem("", home, func(name string) string { return env[name] },
		func(_ context.Context, argv []string) string { return "9.9.9 (" + strings.Join(argv, " ") + ")" })
	sys.LookPath = func(name string) (string, error) {
		if slices.Contains(onPath, name) {
			return "/usr/bin/" + name, nil
		}
		return "", fs.ErrNotExist
	}
	return sys
}

// golden compares got with a golden file, or writes it with -update.
func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", filepath.FromSlash(name))
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if want := testdata(t, name); string(got) != string(want) {
		t.Errorf("the result differs from %s:\n%s\nwant\n%s", name, got, want)
	}
}

func TestClaudeCode(t *testing.T) {
	claude := integration(t, "claude-code")
	const settings = ".claude/settings.json"

	t.Run("SPEC-Integrations-001-AC-07 Claude Code's settings get the three Hooks and lose them again", func(t *testing.T) {
		userHooks := testdata(t, "claude-code/user-hooks.json")
		crlf := testdata(t, "claude-code/crlf-4-spaces.json")
		if !strings.Contains(string(crlf), "\r\n        \"Notification\"") {
			t.Fatal("the fixture crlf-4-spaces.json lost its line ends or its indentation")
		}
		for _, fx := range []setuptest.Fixture{
			{Name: "no settings file", Files: map[string][]byte{".claude/keybindings.json": []byte("{}\n")}},
			{Name: "the user's hooks", Files: map[string][]byte{settings: userHooks}},
			{Name: "4 spaces and CRLF", Files: map[string][]byte{settings: crlf}},
			{Name: "broken", Files: map[string][]byte{settings: testdata(t, "claude-code/broken.json")}, WantChecks: []string{setuptest.CheckBroken}},
			{Name: "another config folder", Files: map[string][]byte{"cc/settings.json": userHooks}, Env: map[string]string{"CLAUDE_CONFIG_DIR": "$HOME/cc"}},
		} {
			t.Run(fx.Name, func(t *testing.T) { setuptest.Run(t, claude, fx) })
		}

		// What setup makes of the user's file, to the byte.
		home := t.TempDir()
		file := filepath.Join(home, filepath.FromSlash(settings))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, userHooks, 0o644); err != nil {
			t.Fatal(err)
		}
		changes, err := claude.Install(context.Background(), system(home, nil), setup.HookCommand{Exe: goldenExe})
		if err != nil || len(changes) != 1 || changes[0].Path != file || changes[0].Format != edit.FormatJSON {
			t.Fatalf("Install: %v, changes %+v; want one change of %s", err, changes, file)
		}
		golden(t, "claude-code/after-user-hooks.json", changes[0].After)
		wantSummary := []string{
			"add Stop hook: notify --agent claude-code --event done",
			"add Notification hook: notify --agent claude-code --event waiting",
			"add StopFailure hook: notify --agent claude-code --event error",
			"add UserPromptSubmit hook: notify --agent claude-code --event running",
			"add PreToolUse hook: notify --agent claude-code --event running",
		}
		if !slices.Equal(changes[0].Summary, wantSummary) {
			t.Errorf("the summary is %q; want %q", changes[0].Summary, wantSummary)
		}
		if strings.Contains(strings.Join(changes[0].Summary, "\n"), "fixture-key") {
			t.Error("the summary shows what the file holds")
		}

		// And what the entries are, whatever the file looks like.
		type hook struct {
			Type    string   `json:"type"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
			Async   bool     `json:"async"`
			Timeout int      `json:"timeout"`
		}
		var after struct {
			Hooks map[string][]struct {
				Matcher *string `json:"matcher"`
				Hooks   []hook  `json:"hooks"`
			} `json:"hooks"`
		}
		if err := json.Unmarshal(changes[0].After, &after); err != nil {
			t.Fatal(err)
		}
		for list, want := range map[string]struct {
			event   string
			matcher string
			at      int // after the user's own entries
		}{
			"Stop":         {"done", "", 1},
			"Notification": {"waiting", "permission_prompt|elicitation_dialog|agent_needs_input", 0},
			"StopFailure":  {"error", "", 0},
			// The start hooks (SPEC-Integrations-001 0.7.0 D16): every tool, so no matcher.
			"UserPromptSubmit": {"running", "", 0},
			"PreToolUse":       {"running", "", 0},
		} {
			entries := after.Hooks[list]
			if len(entries) != want.at+1 || len(entries[want.at].Hooks) != 1 {
				t.Errorf("%s has %d entries; want AgentBell's one at place %d", list, len(entries), want.at+1)
				continue
			}
			entry := entries[want.at]
			wantHook := hook{Type: "command", Command: goldenExe, Args: []string{"notify", "--agent", "claude-code", "--event", want.event}, Async: true, Timeout: 10}
			if got := entry.Hooks[0]; got.Type != wantHook.Type || got.Command != wantHook.Command || !slices.Equal(got.Args, wantHook.Args) || !got.Async || got.Timeout != 10 {
				t.Errorf("%s: the Hook is %+v; want %+v", list, got, wantHook)
			}
			switch {
			case want.matcher == "" && entry.Matcher != nil:
				t.Errorf("%s: the entry has the matcher %q; want none", list, *entry.Matcher)
			case want.matcher != "" && (entry.Matcher == nil || *entry.Matcher != want.matcher):
				t.Errorf("%s: the entry's matcher is %v; want %q", list, entry.Matcher, want.matcher)
			}
		}
	})

	t.Run("SPEC-Integrations-001-AC-08 Claude Code's hook calls and its config folder", func(t *testing.T) {
		const session = "0b7c1a52-5e0f-4b8e-9a51-3f6f6f1d2c11"
		for _, tc := range []struct {
			payload string
			event   alert.Event
			want    alert.Mapped
		}{
			{"stop.json", alert.EventDone, alert.Mapped{Event: alert.EventDone, Session: session}},
			{"notification.json", alert.EventWaiting, alert.Mapped{Event: alert.EventWaiting, Session: session, Message: "Claude needs your permission to use Bash"}},
			// The text of an error is not for a notification: only waiting carries a message.
			{"stop-failure.json", alert.EventError, alert.Mapped{Event: alert.EventError, Session: session}},
		} {
			in := alert.HookInput{Event: tc.event, Payload: testdata(t, "claude-code/payloads/"+tc.payload), Getenv: func(string) string { return "" }}
			if got, ok := noFolder(claude.Map(in)); !ok || got != tc.want {
				t.Errorf("Map of %s gives %+v, %v; want %+v", tc.payload, got, ok, tc.want)
			}
		}
		// Without a payload, or a Hook written by hand without --event, the call still alerts.
		if got, ok := claude.Map(alert.HookInput{Event: alert.EventWaiting}); !ok || got != (alert.Mapped{Event: alert.EventWaiting}) {
			t.Errorf("Map without a payload gives %+v, %v; want waiting", got, ok)
		}
		if got, ok := claude.Map(alert.HookInput{Payload: []byte("not json")}); !ok || got != (alert.Mapped{Event: alert.EventDone}) {
			t.Errorf("Map without an Event gives %+v, %v; want done", got, ok)
		}
		if isHost, id := claude.Host(func(string) string { return "set" }); isHost || id != "" {
			t.Errorf("Host is %v, %q; want never", isHost, id)
		}

		home := t.TempDir()
		cc := filepath.Join(home, "cc")
		env := map[string]string{"CLAUDE_CONFIG_DIR": cc}
		ctx := context.Background()
		if found := claude.Detect(ctx, system(home, env)); found.Installed {
			t.Errorf("Detect without the folder and without claude on PATH: %+v; want not installed", found)
		}
		// The default folder is not looked at when the variable names another.
		if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
			t.Fatal(err)
		}
		if found := claude.Detect(ctx, system(home, env)); found.Installed {
			t.Errorf("Detect with ~/.claude but CLAUDE_CONFIG_DIR elsewhere: %+v; want not installed", found)
		}
		if found := claude.Detect(ctx, system(home, nil)); !found.Installed || !strings.Contains(found.Evidence, ".claude") || found.Version != "" {
			t.Errorf("Detect with ~/.claude: %+v; want installed, the folder as evidence, no version", found)
		}
		if err := os.MkdirAll(cc, 0o700); err != nil {
			t.Fatal(err)
		}
		if found := claude.Detect(ctx, system(home, env)); !found.Installed || found.Evidence != cc+" exists" {
			t.Errorf("Detect with the folder of CLAUDE_CONFIG_DIR: %+v; want installed, with evidence %q", found, cc+" exists")
		}
		if found := claude.Detect(ctx, system(t.TempDir(), nil, "claude")); !found.Installed || found.Evidence != "claude on PATH" || found.Version != "9.9.9 (claude --version)" {
			t.Errorf("Detect with claude on PATH: %+v; want installed, with the version of `claude --version`", found)
		}
		want := filepath.Join(cc, "settings.json")
		changes, err := claude.Install(ctx, system(home, env), setup.HookCommand{Exe: goldenExe})
		if err != nil || len(changes) != 1 || changes[0].Path != want {
			t.Errorf("Install with CLAUDE_CONFIG_DIR: %v, %+v; want one change of %s", err, changes, want)
		}
		if st := claude.Check(ctx, system(home, env), setup.HookCommand{Exe: goldenExe}); !slices.Equal(st.Files, []string{want}) || st.State != setup.HookAbsent {
			t.Errorf("Check with CLAUDE_CONFIG_DIR: files %q, state %q; want %q and absent", st.Files, st.State, want)
		}
		if got := claude.Overlaps(ctx, system(home, env)); len(got) != 0 {
			t.Errorf("Overlaps is %q; want none", got)
		}
		if got := claude.OwnNotifications(ctx, system(home, env)); len(got) != 0 {
			t.Errorf("OwnNotifications is %q; want none", got)
		}
	})
}

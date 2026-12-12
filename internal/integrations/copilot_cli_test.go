// SPDX-License-Identifier: MIT

package integrations_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

func TestCopilotCLI(t *testing.T) {
	copilot := integration(t, "copilot-cli")
	ctx := context.Background()
	const ownFile = ".copilot/hooks/agentbell.json"

	t.Run("SPEC-Integrations-001-AC-15 Copilot CLI gets a hook file of AgentBell's own", func(t *testing.T) {
		team := testdata(t, "copilot-cli/team.json")
		for _, fx := range []setuptest.Fixture{
			{Name: "no hooks folder", Files: map[string][]byte{".copilot/config.json": []byte("{}\n")}},
			{Name: "the user's team.json", Files: map[string][]byte{".copilot/hooks/team.json": team}},
			{Name: "another home folder", Files: map[string][]byte{"cp/hooks/team.json": team}, Env: map[string]string{"COPILOT_HOME": "$HOME/cp"}},
		} {
			t.Run(fx.Name, func(t *testing.T) { setuptest.Run(t, copilot, fx) })
		}

		home := t.TempDir()
		put(t, home, map[string][]byte{".copilot/hooks/team.json": team})
		sys, cmd := system(home, nil), setup.HookCommand{Exe: goldenExe}
		changes, err := copilot.Install(ctx, sys, cmd)
		if err != nil || len(changes) != 1 || changes[0].Path != filepath.Join(home, filepath.FromSlash(ownFile)) || changes[0].Format != edit.FormatOwn {
			t.Fatalf("Install: %v, changes %+v; want one change, the own file", err, changes)
		}
		golden(t, "copilot-cli/agentbell.json", changes[0].After)
		var file struct {
			Version int `json:"version"`
			Hooks   map[string][]struct {
				Type, Matcher, Exec string
				Args                []string
			} `json:"hooks"`
		}
		if err := json.Unmarshal(changes[0].After, &file); err != nil || file.Version != 1 {
			t.Fatalf("the file is not version 1 JSON: %v", err)
		}
		for name, want := range map[string]struct{ event, matcher string }{
			"agentStop":     {"done", ""},
			"notification":  {"waiting", "permission_prompt|elicitation_dialog"},
			"errorOccurred": {"error", ""},
		} {
			hooks := file.Hooks[name]
			if len(hooks) != 1 || hooks[0].Type != "command" || hooks[0].Exec != goldenExe || hooks[0].Matcher != want.matcher ||
				!slices.Equal(hooks[0].Args, []string{"notify", "--agent", "copilot-cli", "--event", want.event}) {
				t.Errorf("%s is %+v; want one exec hook of %s with the matcher %q", name, hooks, want.event, want.matcher)
			}
		}

		// An older file of AgentBell's, for another agentbell that is still there: outdated, and rewritten.
		older := filepath.Join(t.TempDir(), "agentbell")
		if err := os.WriteFile(older, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		prev, err := copilot.Install(ctx, sys, setup.HookCommand{Exe: older})
		if err != nil {
			t.Fatal(err)
		}
		applied(t, prev)
		if st := copilot.Check(ctx, sys, cmd); st.State != setup.HookOutdated {
			t.Errorf("an older file: Check is %q; want outdated", st.State)
		}
		update, err := copilot.Install(ctx, sys, cmd)
		if err != nil || len(update) != 1 || update[0].Summary[0] != "update agentStop hook: notify --agent copilot-cli --event done" {
			t.Fatalf("Install over an older file: %v, %+v; want it updated", err, update)
		}
		applied(t, update)
		if got, _ := os.ReadFile(filepath.Join(home, filepath.FromSlash(ownFile))); string(got) != string(testdata(t, "copilot-cli/agentbell.json")) {
			t.Errorf("the rewritten file differs from the golden file:\n%s", got)
		}
		if got, _ := os.ReadFile(filepath.Join(home, ".copilot", "hooks", "team.json")); string(got) != string(team) {
			t.Error("team.json was changed")
		}
		// The program of an older file is gone: stale.
		if err := os.Remove(older); err != nil {
			t.Fatal(err)
		}
		put(t, home, map[string][]byte{ownFile: prev[0].After})
		if st := copilot.Check(ctx, sys, cmd); st.State != setup.HookStale {
			t.Errorf("a file whose program is gone: Check is %q; want stale", st.State)
		}
		// Anything else in the file's place, broken or not, is outdated: setup writes it anew.
		for _, other := range []string{"{\"version\": 1, \"hooks\": {}}\n", "{ not json\n", ""} {
			put(t, home, map[string][]byte{ownFile: []byte(other)})
			if st := copilot.Check(ctx, sys, cmd); st.State != setup.HookOutdated {
				t.Errorf("agentbell.json %q: Check is %q; want outdated", other, st.State)
			}
			if again, err := copilot.Install(ctx, sys, cmd); err != nil || len(again) != 1 || string(again[0].After) != string(testdata(t, "copilot-cli/agentbell.json")) {
				t.Errorf("Install over agentbell.json %q: %v, %+v; want it written anew", other, err, again)
			}
		}
	})

	t.Run("SPEC-Integrations-001-AC-16 Copilot CLI's hook calls, and the restart it needs", func(t *testing.T) {
		for _, tc := range []struct {
			payload string
			event   alert.Event
			want    alert.Mapped
			ok      bool
		}{
			{"notification-permission.json", alert.EventWaiting, alert.Mapped{Event: alert.EventWaiting, Session: "cp-1", Message: "Copilot wants to run: npm test"}, true},
			{"notification-elicitation.json", alert.EventWaiting, alert.Mapped{Event: alert.EventWaiting, Session: "cp-1", Message: "Which branch should I use?"}, true},
			{"notification-idle.json", alert.EventWaiting, alert.Mapped{}, false},
			{"agent-stop.json", alert.EventDone, alert.Mapped{Event: alert.EventDone, Session: "cp-1"}, true},
			{"error-occurred.json", alert.EventError, alert.Mapped{Event: alert.EventError, Session: "cp-1"}, true},
		} {
			in := alert.HookInput{Event: tc.event, Payload: testdata(t, "copilot-cli/payloads/"+tc.payload)}
			if got, ok := noFolder(copilot.Map(in)); ok != tc.ok || got != tc.want {
				t.Errorf("Map of %s gives %+v, %v; want %+v, %v", tc.payload, got, ok, tc.want, tc.ok)
			}
		}
		// Without a payload the Hook's own Event stands (D1).
		if got, ok := copilot.Map(alert.HookInput{Event: alert.EventWaiting}); !ok || got != (alert.Mapped{Event: alert.EventWaiting}) {
			t.Errorf("Map without a payload gives %+v, %v; want waiting", got, ok)
		}

		home := t.TempDir()
		sys, cmd := system(home, nil), setup.HookCommand{Exe: goldenExe}
		if st := copilot.Check(ctx, sys, cmd); st.State != setup.HookAbsent || len(st.Notes) != 0 {
			t.Errorf("without the file Check is %q with notes %q; want absent and none", st.State, st.Notes)
		}
		changes, err := copilot.Install(ctx, sys, cmd)
		if err != nil {
			t.Fatal(err)
		}
		applied(t, changes)
		if st := copilot.Check(ctx, sys, cmd); st.State != setup.HookInstalled || !slices.Contains(st.Notes, "Restart Copilot CLI to load the hook") {
			t.Errorf("after setup Check is %q with notes %q; want installed and the restart note", st.State, st.Notes)
		}
		// Detect: copilot on PATH, or its home folder.
		if d := copilot.Detect(ctx, system(t.TempDir(), nil, "copilot")); !d.Installed || d.Version == "" {
			t.Errorf("copilot on PATH: Detect gives %+v; want installed with its version", d)
		}
		if d := copilot.Detect(ctx, sys); !d.Installed {
			t.Errorf("with ~/.copilot: Detect gives %+v; want installed", d)
		}
		if d := copilot.Detect(ctx, system(t.TempDir(), nil)); d.Installed {
			t.Errorf("with nothing: Detect gives %+v; want not installed", d)
		}
	})
}

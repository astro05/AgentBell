// SPDX-License-Identifier: MIT

package integrations_test

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

func TestGrokBuild(t *testing.T) {
	grok := integration(t, "grok-build")
	ctx := context.Background()
	cmd := setup.HookCommand{Exe: goldenExe}
	tui := map[string][]byte{".grok/config.toml": testdata(t, "grok-build/config.toml")}
	desktop := map[string][]byte{".cursor/hooks.json": testdata(t, "grok-build/user-hooks.json")}

	t.Run("SPEC-Integrations-001-AC-19 the TUI's own file and the desktop app's hooks.json, each where its part is", func(t *testing.T) {
		both := map[string][]byte{}
		for name, b := range tui {
			both[name] = b
		}
		for name, b := range desktop {
			both[name] = b
		}
		for _, fx := range []setuptest.Fixture{
			{Name: "TUI only", Files: tui},
			{Name: "desktop only, with the user's hooks", Files: desktop},
			{Name: "desktop only, no hooks.json yet", Files: map[string][]byte{".cursor/argv.json": []byte("{}\n")}},
			{Name: "both", Files: both},
			{Name: "another TUI home", Files: map[string][]byte{"g/config.toml": testdata(t, "grok-build/config.toml")}, Env: map[string]string{"GROK_HOME": "$HOME/g"}},
			{Name: "broken hooks.json", Files: map[string][]byte{".cursor/hooks.json": testdata(t, "grok-build/broken.json")}, WantChecks: []string{setuptest.CheckBroken}},
		} {
			t.Run(fx.Name, func(t *testing.T) { setuptest.Run(t, grok, fx) })
		}

		for _, tc := range []struct {
			name  string
			files map[string][]byte
			want  []string
		}{
			{"TUI only", tui, []string{".grok/hooks/agentbell.json"}},
			{"desktop only", desktop, []string{".cursor/hooks.json"}},
			{"both", both, []string{".grok/hooks/agentbell.json", ".cursor/hooks.json"}},
		} {
			home := t.TempDir()
			put(t, home, tc.files)
			changes, err := grok.Install(ctx, system(home, nil), cmd)
			if err != nil || len(changes) != len(tc.want) {
				t.Fatalf("%s: Install: %v, %d changes; want %d", tc.name, err, len(changes), len(tc.want))
			}
			for i, c := range changes {
				if c.Path != filepath.Join(home, filepath.FromSlash(tc.want[i])) {
					t.Errorf("%s: change %d is of %s; want %s", tc.name, i, c.Path, tc.want[i])
				}
				switch filepath.Base(c.Path) {
				case "agentbell.json":
					golden(t, "grok-build/agentbell.json", c.After)
				case "hooks.json":
					golden(t, "grok-build/after-user-hooks.json", c.After)
				}
			}
		}

		// A hooks.json AgentBell makes holds the version it needs.
		home := t.TempDir()
		put(t, home, map[string][]byte{".cursor/argv.json": []byte("{}\n")})
		changes, err := grok.Install(ctx, system(home, nil), cmd)
		if err != nil || len(changes) != 1 {
			t.Fatalf("Install: %v, changes %+v; want hooks.json", err, changes)
		}
		golden(t, "grok-build/new-hooks.json", changes[0].After)

		// So does an empty one; with AgentBell's entry gone it is empty again.
		home = t.TempDir()
		put(t, home, map[string][]byte{".cursor/hooks.json": {}})
		sys := system(home, nil)
		changes, err = grok.Install(ctx, sys, cmd)
		if err != nil || len(changes) != 1 {
			t.Fatalf("Install over an empty hooks.json: %v, changes %+v", err, changes)
		}
		golden(t, "grok-build/new-hooks.json", changes[0].After)
		applied(t, changes)
		changes, err = grok.Remove(ctx, sys)
		if err != nil || len(changes) != 1 || changes[0].After == nil || len(changes[0].After) != 0 {
			t.Errorf("Remove: %v, changes %+v; want hooks.json empty again", err, changes)
		}

		// Install and Check run no program: the version is Detect's business.
		home = t.TempDir()
		put(t, home, desktop)
		sys = system(home, nil, "grok")
		sys.Version = func(_ context.Context, argv []string) string {
			t.Errorf("%q was run", argv)
			return ""
		}
		if _, err := grok.Install(ctx, sys, cmd); err != nil {
			t.Errorf("Install: %v", err)
		}
		grok.Check(ctx, sys, cmd)

		// A broken hooks.json that holds nothing of AgentBell's doesn't stop the TUI's file going.
		home = t.TempDir()
		put(t, home, tui)
		sys = system(home, nil)
		changes, err = grok.Install(ctx, sys, cmd)
		if err != nil || len(changes) != 1 {
			t.Fatalf("Install for the TUI: %v, changes %+v", err, changes)
		}
		applied(t, changes)
		put(t, home, map[string][]byte{".cursor/hooks.json": testdata(t, "grok-build/broken.json")})
		changes, err = grok.Remove(ctx, sys)
		if err != nil || len(changes) != 1 || changes[0].Path != filepath.Join(home, ".grok", "hooks", "agentbell.json") {
			t.Errorf("Remove with a broken hooks.json: %v, changes %+v; want the TUI's file to go", err, changes)
		}
	})

	t.Run("SPEC-Integrations-001-AC-61 the desktop app's hooks.json gets the two start hooks next to stop", func(t *testing.T) {
		const file = ".cursor/hooks.json"
		entries := func(t *testing.T, b []byte) map[string][]string {
			t.Helper()
			var doc struct {
				Hooks map[string][]map[string]any `json:"hooks"`
			}
			if err := json.Unmarshal(b, &doc); err != nil {
				t.Fatalf("hooks.json: %v\n%s", err, b)
			}
			out := map[string][]string{}
			for event, list := range doc.Hooks {
				for _, entry := range list {
					if len(entry) != 1 {
						t.Errorf("the %s entry %v has more than a command (D17)", event, entry)
					}
					out[event] = append(out[event], entry["command"].(string))
				}
			}
			return out
		}
		want := map[string]string{
			"stop":               "agentbell notify --agent grok-build",
			"beforeSubmitPrompt": "agentbell notify --agent grok-build --event running",
			"preToolUse":         "agentbell notify --agent grok-build --event running",
		}
		for _, tc := range []struct {
			what   string
			before []byte            // nil: no hooks.json
			user   map[string]string // the user's own entries, kept first
			state  setup.HookState   // Check before Install
		}{
			{"no hooks.json yet", nil, nil, setup.HookAbsent},
			{"the user's own hooks.json", testdata(t, "grok-build/user-hooks.json"), map[string]string{"stop": "make test", "afterFileEdit": "./format.sh"}, setup.HookAbsent},
			{"a hooks.json as AgentBell 0.9 wrote it", []byte("{\n  \"version\": 1,\n  \"hooks\": {\n    \"stop\": [\n      {\n        \"command\": \"agentbell notify --agent grok-build\"\n      }\n    ]\n  }\n}\n"), nil, setup.HookPartial},
		} {
			home := t.TempDir()
			put(t, home, map[string][]byte{".cursor/argv.json": []byte("{}\n")})
			if tc.before != nil {
				put(t, home, map[string][]byte{file: tc.before})
			}
			sys := system(home, nil)
			if st := grok.Check(ctx, sys, cmd); st.State != tc.state {
				t.Errorf("%s: Check before Install says %s; want %s", tc.what, st.State, tc.state)
			}
			changes, err := grok.Install(ctx, sys, cmd)
			if err != nil || len(changes) != 1 {
				t.Fatalf("%s: Install: %v, %d changes; want hooks.json", tc.what, err, len(changes))
			}
			got := entries(t, changes[0].After)
			for event, line := range want {
				list := got[event]
				if len(list) == 0 || list[len(list)-1] != line || strings.Count(strings.Join(list, "\n"), "agentbell") != 1 {
					t.Errorf("%s: %s holds %q; want AgentBell's %q once, last", tc.what, event, list, line)
				}
			}
			for event, line := range tc.user {
				if len(got[event]) == 0 || got[event][0] != line {
					t.Errorf("%s: the user's %s entry %q is gone or not first: %q", tc.what, event, line, got[event])
				}
			}
			if _, waits := got["beforeShellExecution"]; waits || len(got) != len(want)+len(tc.user)-min(len(tc.user), 1) {
				t.Errorf("%s: the file holds the events %v", tc.what, got)
			}
			applied(t, changes)
			st := grok.Check(ctx, sys, cmd)
			if st.State != setup.HookInstalled || st.Events[alert.EventRunning] != setup.HookInstalled {
				t.Errorf("%s: Check after Install says %s, running %s; want installed", tc.what, st.State, st.Events[alert.EventRunning])
			}
			if _, has := st.Events[alert.EventWaiting]; has {
				t.Errorf("%s: the desktop app alone offers waiting: %v", tc.what, st.Events)
			}
			removed, err := grok.Remove(ctx, sys)
			if err != nil || len(removed) != 1 {
				t.Fatalf("%s: Remove: %v, %d changes", tc.what, err, len(removed))
			}
			if tc.user != nil && !bytes.Equal(removed[0].After, tc.before) {
				t.Errorf("%s: Remove leaves\n%s\nwant the user's file as it was", tc.what, removed[0].After)
			}
			if bytes.Contains(removed[0].After, []byte("agentbell")) {
				t.Errorf("%s: Remove leaves an AgentBell entry:\n%s", tc.what, removed[0].After)
			}
		}

		// A start hook of the app maps to running, with the app's Session and folder.
		payload := []byte(`{"conversation_id":"c-9","hook_event_name":"beforeSubmitPrompt","prompt":"SECRET","workspace_roots":["/Users/u/grok"]}`)
		got, ok := grok.Map(alert.HookInput{Event: alert.EventRunning, Payload: payload, Getenv: func(string) string { return "" }})
		if !ok || got.Event != alert.EventRunning || got.Session != "c-9" || got.Folder != "/Users/u/grok" || got.Message != "" {
			t.Errorf("Map of a desktop start hook gives %+v, %v; want running for c-9 in /Users/u/grok", got, ok)
		}
	})

	t.Run("SPEC-Integrations-001-AC-20 the desktop's status, and the TUI's three events", func(t *testing.T) {
		mapAll(t, grok, "grok-build", map[string]alert.Mapped{
			"desktop-error.json":     {Event: alert.EventError, Session: "c-9"},
			"desktop-completed.json": {Event: alert.EventDone, Session: "c-9"},
			"stop.json":              {Event: alert.EventDone, Session: "g-1"},
			"notification.json":      {Event: alert.EventWaiting, Session: "g-1", Message: "Allow bash: make test?"},
			"stop-failure.json":      {Event: alert.EventError, Session: "g-1"},
		}, func(file string) alert.Event {
			return map[string]alert.Event{"stop.json": alert.EventDone, "notification.json": alert.EventWaiting, "stop-failure.json": alert.EventError}[file]
		})
		for file, event := range map[string]alert.Event{"stop-session-end.json": alert.EventDone, "stop-subagent.json": alert.EventDone, "desktop-aborted.json": ""} {
			if got, ok := grok.Map(alert.HookInput{Event: event, Payload: testdata(t, "grok-build/payloads/"+file)}); ok {
				t.Errorf("Map of %s gives %+v; want no Alert", file, got)
			}
		}
		// The desktop app also runs Claude Code's Stop hook, which says done: the status still decides.
		mapAll(t, grok, "grok-build", map[string]alert.Mapped{
			"desktop-error.json":     {Event: alert.EventError, Session: "c-9"},
			"desktop-completed.json": {Event: alert.EventDone, Session: "c-9"},
		}, func(string) alert.Event { return alert.EventDone })
		if got, ok := grok.Map(alert.HookInput{Event: alert.EventDone, Payload: testdata(t, "grok-build/payloads/desktop-aborted.json")}); ok {
			t.Errorf("Map of desktop-aborted.json for a done Hook gives %+v; want no Alert", got)
		}
	})
}

// SPDX-License-Identifier: MIT

package integrations_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

func TestAntigravityCLI(t *testing.T) {
	agy := integration(t, "antigravity-cli")
	ctx := context.Background()
	const hooks = ".gemini/config/hooks.json"
	cmd := setup.HookCommand{Exe: goldenExe}

	t.Run("SPEC-Integrations-001-AC-13 Antigravity CLI gets a hook of AgentBell's own name, with no Event", func(t *testing.T) {
		for _, fx := range []setuptest.Fixture{
			{Name: "no hooks file", Files: map[string][]byte{".gemini/config/config.json": []byte("{}\n")}},
			{Name: "the user's hooks", Files: map[string][]byte{hooks: testdata(t, "antigravity-cli/user-hooks.json")}},
			{Name: "broken hooks file", Files: map[string][]byte{hooks: testdata(t, "antigravity-cli/broken.json")}, WantChecks: []string{setuptest.CheckBroken}},
		} {
			t.Run(fx.Name, func(t *testing.T) { setuptest.Run(t, agy, fx) })
		}
		home := t.TempDir()
		put(t, home, map[string][]byte{hooks: testdata(t, "antigravity-cli/user-hooks.json")})
		sys := system(home, nil)
		changes, err := agy.Install(ctx, sys, cmd)
		if err != nil || len(changes) != 1 || !slices.Equal(changes[0].Summary, []string{"add Stop hook: notify --agent antigravity-cli", "add PreInvocation hook: notify --agent antigravity-cli --event running", "add PreToolUse hook: notify --agent antigravity-cli --event running"}) {
			t.Fatalf("Install: %v, changes %+v; want one change adding the Stop hook without an Event and the two start hooks", err, changes)
		}
		golden(t, "antigravity-cli/after-user-hooks.json", changes[0].After)
		if !strings.Contains(string(changes[0].After), `"command": "agentbell notify --agent antigravity-cli",`) {
			t.Error("the hook names an Event, or isn't the line form")
		}
		applied(t, changes)
		if st := agy.Check(ctx, sys, cmd); st.State != setup.HookInstalled || !slices.Equal(st.Notes, []string{"Restart Antigravity CLI to load the hook"}) {
			t.Errorf("after setup Check is %q with notes %q; want installed and the restart note", st.State, st.Notes)
		}
		if d := agy.Detect(ctx, sys); !d.Installed {
			t.Errorf("Detect with ~/.gemini/config: %+v; want installed", d)
		}
		if d := agy.Detect(ctx, system(t.TempDir(), nil, "agy")); !d.Installed || d.Version != "9.9.9 (agy --version)" {
			t.Errorf("Detect with agy on PATH: %+v", d)
		}
	})

	t.Run("SPEC-Integrations-001-AC-14 Antigravity CLI's Stop payload decides between done and error", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			payload []byte
			want    alert.Mapped
			ok      bool
		}{
			{"a turn that ended", testdata(t, "antigravity-cli/payloads/stop-done.json"), alert.Mapped{Event: alert.EventDone, Session: "ag-1"}, true},
			{"a turn that failed", testdata(t, "antigravity-cli/payloads/stop-error.json"), alert.Mapped{Event: alert.EventError, Session: "ag-1"}, true},
			{"an error alone", []byte(`{"error":"quota exceeded"}`), alert.Mapped{Event: alert.EventError}, true},
			{"ERROR in another case", []byte(`{"terminationReason":"error"}`), alert.Mapped{Event: alert.EventError}, true},
			{"a turn the user cancelled", testdata(t, "antigravity-cli/payloads/stop-cancelled.json"), alert.Mapped{}, false},
			{"no payload", nil, alert.Mapped{Event: alert.EventDone}, true},
			{"not JSON", []byte("{"), alert.Mapped{Event: alert.EventDone}, true},
		} {
			if got, ok := noFolder(agy.Map(alert.HookInput{Payload: tc.payload})); ok != tc.ok || got != tc.want {
				t.Errorf("%s: Map gives %+v, %v; want %+v, %v", tc.name, got, ok, tc.want, tc.ok)
			}
		}
	})
}

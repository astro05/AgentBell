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

func TestAuggie(t *testing.T) {
	a := integration(t, "auggie")
	ctx := context.Background()
	const settings = ".augment/settings.json"
	cmd := setup.HookCommand{Exe: goldenExe}

	t.Run("SPEC-Integrations-001-AC-25 Auggie's settings get two hooks in argv form", func(t *testing.T) {
		user := testdata(t, "auggie/user-settings.jsonc")
		for _, fx := range []setuptest.Fixture{
			{Name: "no settings file", Files: map[string][]byte{".augment/session.json": []byte("{}\n")}},
			{Name: "models, MCP servers, comments and the user's hooks", Files: map[string][]byte{settings: user}},
			{Name: "broken settings", Files: map[string][]byte{settings: testdata(t, "auggie/broken.json")}, WantChecks: []string{setuptest.CheckBroken}},
		} {
			t.Run(fx.Name, func(t *testing.T) { setuptest.Run(t, a, fx) })
		}
		home := t.TempDir()
		put(t, home, map[string][]byte{settings: user})
		changes, err := a.Install(ctx, system(home, nil), cmd)
		if err != nil || len(changes) != 1 {
			t.Fatalf("Install: %v, changes %+v; want one change", err, changes)
		}
		golden(t, "auggie/after-user-settings.jsonc", changes[0].After)
		after := string(changes[0].After)
		for _, want := range []string{`"command": "` + goldenExe + `"`, `"args": [`, `"timeout": 10000`, "// Auggie settings of a user"} {
			if !strings.Contains(after, want) {
				t.Errorf("the result has no %s", want)
			}
		}
		if !slices.Equal(changes[0].Summary, []string{"add Stop hook: notify --agent auggie", "add Notification hook: notify --agent auggie --event waiting", "add PromptSubmit hook: notify --agent auggie --event running", "add PreToolUse hook: notify --agent auggie --event running"}) {
			t.Errorf("the summary is %q; want the Stop hook without an Event, the Notification hook waiting, the two start hooks running", changes[0].Summary)
		}
	})

	t.Run("SPEC-Integrations-001-AC-26 Auggie's Stop says why the turn ended; a notification waits", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			event   alert.Event
			payload []byte
			want    alert.Mapped
		}{
			{"a turn that ended", "", testdata(t, "auggie/payloads/stop-end-turn.json"), alert.Mapped{Event: alert.EventDone, Session: "conv-xyz789"}},
			{"a turn that failed", "", testdata(t, "auggie/payloads/stop-error.json"), alert.Mapped{Event: alert.EventError, Session: "conv-xyz789"}},
			{"a Stop without a payload", "", nil, alert.Mapped{Event: alert.EventDone}},
			{"a turn the user interrupted", "", testdata(t, "auggie/payloads/stop-interrupted.json"), alert.Mapped{}},
			{"a notification", alert.EventWaiting, testdata(t, "auggie/payloads/notification.json"), alert.Mapped{Event: alert.EventWaiting, Session: "conv-xyz789", Message: "Auggie needs your input"}},
			{"an error notification", alert.EventWaiting, testdata(t, "auggie/payloads/notification-error.json"), alert.Mapped{Event: alert.EventError, Session: "conv-xyz789"}},
		} {
			if got, ok := noFolder(a.Map(alert.HookInput{Event: tc.event, Payload: tc.payload})); ok != (tc.want != alert.Mapped{}) || got != tc.want {
				t.Errorf("%s: Map gives %+v, %v; want %+v", tc.name, got, ok, tc.want)
			}
		}
	})
}

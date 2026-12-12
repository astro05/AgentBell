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

func TestQwenCode(t *testing.T) {
	qwen := integration(t, "qwen-code")
	ctx := context.Background()
	const settings = ".qwen/settings.json"
	cmd := setup.HookCommand{Exe: goldenExe}

	t.Run("SPEC-Integrations-001-AC-21 Qwen Code's settings get the three Hooks in line form", func(t *testing.T) {
		user := testdata(t, "qwen-code/user-settings.jsonc")
		for _, fx := range []setuptest.Fixture{
			{Name: "no settings file", Files: map[string][]byte{".qwen/installation_id": []byte("x\n")}},
			{Name: "the user's settings with comments", Files: map[string][]byte{settings: user}},
			{Name: "another home folder", Files: map[string][]byte{"q/settings.json": user}, Env: map[string]string{"QWEN_HOME": "$HOME/q"}},
			{Name: "broken settings", Files: map[string][]byte{settings: testdata(t, "qwen-code/broken.json")}, WantChecks: []string{setuptest.CheckBroken}},
		} {
			t.Run(fx.Name, func(t *testing.T) { setuptest.Run(t, qwen, fx) })
		}
		home := t.TempDir()
		put(t, home, map[string][]byte{settings: user})
		changes, err := qwen.Install(ctx, system(home, nil), cmd)
		if err != nil || len(changes) != 1 {
			t.Fatalf("Install: %v, changes %+v; want one change", err, changes)
		}
		golden(t, "qwen-code/after-user-settings.jsonc", changes[0].After)
		after := string(changes[0].After)
		for _, want := range []string{`"matcher": "permission_prompt"`, `"timeout": 10`, `"command": "agentbell notify --agent qwen-code --event error"`, "// mine"} {
			if !strings.Contains(after, want) {
				t.Errorf("the result has no %s", want)
			}
		}
		if strings.Contains(after, "async") || strings.Contains(after, goldenExe) {
			t.Error("the result has async or the program's path: want the line form without async")
		}
	})

	t.Run("SPEC-Integrations-001-AC-22 Qwen Code's terminal bell, hook calls, restart and switch", func(t *testing.T) {
		for _, tc := range []struct {
			settings string // "": none
			want     []string
		}{
			{"{}", []string{"Qwen Code general.terminalBell"}},
			{`{"general": {"terminalBell": true}}`, []string{"Qwen Code general.terminalBell"}},
			{`{"general": {"terminalBell": false}}`, nil},
		} {
			home := t.TempDir()
			put(t, home, map[string][]byte{settings: []byte(tc.settings)})
			if got := qwen.OwnNotifications(ctx, system(home, nil)); !slices.Equal(got, tc.want) {
				t.Errorf("settings %q: OwnNotifications is %q; want %q", tc.settings, got, tc.want)
			}
		}
		if got := qwen.OwnNotifications(ctx, system(t.TempDir(), nil)); got != nil {
			t.Errorf("without Qwen Code OwnNotifications is %q; want none", got)
		}

		for _, tc := range []struct {
			payload string
			event   alert.Event
			want    alert.Mapped
		}{
			{"stop.json", alert.EventDone, alert.Mapped{Event: alert.EventDone, Session: "qw-1"}},
			{"notification.json", alert.EventWaiting, alert.Mapped{Event: alert.EventWaiting, Session: "qw-1", Message: "Qwen Code needs your permission to use run_shell_command"}},
			{"stop-failure.json", alert.EventError, alert.Mapped{Event: alert.EventError, Session: "qw-1"}},
		} {
			if got, ok := noFolder(qwen.Map(alert.HookInput{Event: tc.event, Payload: testdata(t, "qwen-code/payloads/"+tc.payload)})); !ok || got != tc.want {
				t.Errorf("Map of %s gives %+v, %v; want %+v", tc.payload, got, ok, tc.want)
			}
		}

		home := t.TempDir()
		sys := system(home, nil)
		if st := qwen.Check(ctx, sys, cmd); st.State != setup.HookAbsent || len(st.Notes) != 0 {
			t.Errorf("without the Hooks Check is %q with notes %q; want absent and none", st.State, st.Notes)
		}
		put(t, home, map[string][]byte{settings: []byte("{ \"disableAllHooks\": true }\n")})
		changes, err := qwen.Install(ctx, sys, cmd)
		if err != nil {
			t.Fatal(err)
		}
		applied(t, changes)
		want := []string{"Restart Qwen Code to load the hook", "Qwen Code runs no hooks while disableAllHooks is true"}
		if st := qwen.Check(ctx, sys, cmd); st.State != setup.HookInstalled || !slices.Equal(st.Notes, want) {
			t.Errorf("after setup with disableAllHooks Check is %q with notes %q; want installed and %q", st.State, st.Notes, want)
		}
		if d := qwen.Detect(ctx, sys); !d.Installed {
			t.Errorf("Detect with ~/.qwen: %+v; want installed", d)
		}
	})
}

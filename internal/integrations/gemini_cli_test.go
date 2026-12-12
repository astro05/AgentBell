// SPDX-License-Identifier: MIT

package integrations_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

func TestGeminiCLI(t *testing.T) {
	gemini := integration(t, "gemini-cli")
	ctx := context.Background()
	const settings = ".gemini/settings.json"
	cmd := setup.HookCommand{Exe: goldenExe}

	t.Run("SPEC-Integrations-001-AC-11 Gemini CLI's settings, comments and trailing commas kept", func(t *testing.T) {
		user := testdata(t, "gemini-cli/user-settings.jsonc")
		for _, fx := range []setuptest.Fixture{
			{Name: "no settings file", Files: map[string][]byte{".gemini/oauth_creds.json": []byte("{}\n")}},
			{Name: "the user's settings with comments", Files: map[string][]byte{settings: user}},
			{Name: "another home folder", Files: map[string][]byte{"gh/.gemini/settings.json": user}, Env: map[string]string{"GEMINI_CLI_HOME": "$HOME/gh"}},
			{Name: "broken settings", Files: map[string][]byte{settings: testdata(t, "gemini-cli/broken.json")}, WantChecks: []string{setuptest.CheckBroken}},
		} {
			t.Run(fx.Name, func(t *testing.T) { setuptest.Run(t, gemini, fx) })
		}

		home := t.TempDir()
		put(t, home, map[string][]byte{settings: user})
		changes, err := gemini.Install(ctx, system(home, nil), cmd)
		if err != nil || len(changes) != 1 || changes[0].Path != filepath.Join(home, ".gemini", "settings.json") {
			t.Fatalf("Install: %v, changes %+v; want one change of settings.json", err, changes)
		}
		after := string(changes[0].After)
		golden(t, "gemini-cli/after-user-settings.jsonc", changes[0].After)
		for _, kept := range []string{"// Gemini CLI settings of a user.", "/* the user's own hook */", `"theme": "GitHub",`, "\"timeout\": 5000 },"} {
			if !strings.Contains(after, kept) {
				t.Errorf("the result lost %q", kept)
			}
		}
		for _, want := range []string{`"matcher": "ToolPermission"`, `"timeout": 10000`, `"command": "agentbell notify --agent gemini-cli --event waiting"`} {
			if !strings.Contains(after, want) {
				t.Errorf("the result has no %s", want)
			}
		}
	})

	t.Run("SPEC-Integrations-001-AC-12 Gemini CLI's hook calls, its own notifications and its hooks switch", func(t *testing.T) {
		for _, tc := range []struct {
			payload string
			event   alert.Event
			want    alert.Mapped
		}{
			{"after-agent.json", alert.EventDone, alert.Mapped{Event: alert.EventDone, Session: "gm-1"}},
			{"notification.json", alert.EventWaiting, alert.Mapped{Event: alert.EventWaiting, Session: "gm-1", Message: "Tool run_shell_command requires approval"}},
		} {
			if got, ok := noFolder(gemini.Map(alert.HookInput{Event: tc.event, Payload: testdata(t, "gemini-cli/payloads/"+tc.payload)})); !ok || got != tc.want {
				t.Errorf("Map of %s gives %+v, %v; want %+v", tc.payload, got, ok, tc.want)
			}
		}

		for _, tc := range []struct {
			settings string
			want     []string
		}{
			{"", nil},
			{"{}", nil},
			{`{"general": {"enableNotifications": false}}`, nil},
			{`{"general": {"enableNotifications": true}}`, []string{"Gemini CLI general.enableNotifications"}},
		} {
			home := t.TempDir()
			if tc.settings != "" {
				put(t, home, map[string][]byte{settings: []byte(tc.settings)})
			}
			if got := gemini.OwnNotifications(ctx, system(home, nil)); !slices.Equal(got, tc.want) {
				t.Errorf("settings %q: OwnNotifications is %q; want %q", tc.settings, got, tc.want)
			}
		}

		// hooksConfig.enabled = false: Gemini CLI runs no hook, and status says so (Q7).
		home := t.TempDir()
		put(t, home, map[string][]byte{settings: []byte("{\n  \"hooksConfig\": { \"enabled\": false }\n}\n")})
		sys := system(home, nil)
		changes, err := gemini.Install(ctx, sys, cmd)
		if err != nil {
			t.Fatal(err)
		}
		applied(t, changes)
		if st := gemini.Check(ctx, sys, cmd); st.State != setup.HookInstalled || !slices.Equal(st.Notes, []string{"Gemini CLI runs no hooks while hooksConfig.enabled is false"}) {
			t.Errorf("with hooksConfig.enabled false Check is %q with notes %q; want installed and the note", st.State, st.Notes)
		}

		// Detect: gemini on PATH; its settings file; GEMINI_CLI_HOME's folder; not ~/.gemini alone,
		// which Antigravity CLI makes too.
		if d := gemini.Detect(ctx, system(t.TempDir(), nil, "gemini")); !d.Installed || d.Version != "9.9.9 (gemini --version)" {
			t.Errorf("Detect with gemini on PATH: %+v", d)
		}
		if d := gemini.Detect(ctx, sys); !d.Installed {
			t.Errorf("Detect with ~/.gemini/settings.json: %+v; want installed", d)
		}
		home = t.TempDir()
		put(t, home, map[string][]byte{".gemini/config/hooks.json": []byte("{}\n")})
		if d := gemini.Detect(ctx, system(home, nil)); d.Installed {
			t.Errorf("Detect with ~/.gemini of Antigravity CLI only: %+v; want not installed", d)
		}
		put(t, home, map[string][]byte{"gh/.gemini/projects.json": []byte("{}\n")})
		if d := gemini.Detect(ctx, system(home, map[string]string{"GEMINI_CLI_HOME": filepath.Join(home, "gh")})); !d.Installed {
			t.Errorf("Detect with GEMINI_CLI_HOME's folder: %+v; want installed", d)
		}
	})
}

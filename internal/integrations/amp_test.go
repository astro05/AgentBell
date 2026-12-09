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

// pluginLine is the first line of every plugin AgentBell writes (D10).
const pluginLine = "// AgentBell plugin: managed by agentbell setup; remove with agentbell uninstall.\n"

func TestAmp(t *testing.T) {
	amp := integration(t, "amp")
	ctx := context.Background()
	cmd := setup.HookCommand{Exe: goldenExe}

	t.Run("SPEC-Integrations-001-AC-37 Amp gets a plugin of AgentBell's own", func(t *testing.T) {
		for _, fx := range []setuptest.Fixture{
			{Name: "no plugins folder", Files: map[string][]byte{".config/amp/settings.json": []byte("{}\n")}},
			{Name: "the user's own plugin", Files: map[string][]byte{".config/amp/plugins/mine.js": testdata(t, "amp/mine.js")}},
			{Name: "XDG_CONFIG_HOME", Files: map[string][]byte{"xdg/amp/plugins/mine.js": testdata(t, "amp/mine.js")}, Env: map[string]string{"XDG_CONFIG_HOME": "$HOME/xdg"}},
		} {
			t.Run(fx.Name, func(t *testing.T) { setuptest.Run(t, amp, fx) })
		}
		home := t.TempDir()
		changes, err := amp.Install(ctx, system(home, nil), cmd)
		if err != nil || len(changes) != 1 || changes[0].Path != filepath.Join(home, ".config", "amp", "plugins", "agentbell.js") {
			t.Fatalf("Install: %v, changes %+v; want one change, the plugin", err, changes)
		}
		after := string(changes[0].After)
		if !strings.HasPrefix(after, pluginLine) || !strings.Contains(after, `const exe = "/opt/agent bell \u00e9/agentbell";`) {
			t.Errorf("the plugin doesn't start with the D10 line or doesn't hold the path as an ASCII JSON string:\n%s", after)
		}
		applied(t, changes)
		if st := amp.Check(ctx, system(home, nil), cmd); st.State != setup.HookInstalled || !slices.Equal(st.Notes, []string{"Restart Amp, or reload its configuration, to load the plugin"}) {
			t.Errorf("Check: %+v; want installed with the restart note", st)
		}
		if st := amp.Check(ctx, system(home, nil), setup.HookCommand{Exe: filepath.Join(home, "gone", "agentbell")}); st.State != setup.HookStale {
			t.Errorf("Check for another program: %q; want stale, the program the plugin runs is gone", st.State)
		}
	})

	t.Run("SPEC-Integrations-001-AC-38 Amp's own sounds are on unless amp.notifications.enabled is false", func(t *testing.T) {
		home := t.TempDir()
		put(t, home, map[string][]byte{".config/amp/settings.json": []byte("{\n  \"amp.dangerouslyAllowAll\": false\n}\n")})
		if got := amp.OwnNotifications(ctx, system(home, nil)); !slices.Equal(got, []string{"Amp amp.notifications.enabled"}) {
			t.Errorf("without the setting: %q; want [Amp amp.notifications.enabled]", got)
		}
		put(t, home, map[string][]byte{".config/amp/settings.jsonc": testdata(t, "amp/settings-off.jsonc")})
		if got := amp.OwnNotifications(ctx, system(home, nil)); len(got) != 0 {
			t.Errorf("with it false in settings.jsonc: %q; want none", got)
		}
		if got := amp.OwnNotifications(ctx, system(t.TempDir(), nil)); len(got) != 0 {
			t.Errorf("without Amp: %q; want none", got)
		}
		for status, want := range map[string]alert.Event{"done": alert.EventDone, "error": alert.EventError} {
			if got, ok := amp.Map(alert.HookInput{Event: want, Payload: []byte(`{"session":"T-1","message":""}`)}); !ok || got != (alert.Mapped{Event: want, Session: "T-1"}) {
				t.Errorf("Map of the plugin's %s: %+v, %v", status, got, ok)
			}
		}
	})
}

// SPDX-License-Identifier: MIT

package integrations_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

func TestOpenCode(t *testing.T) {
	opencode := integration(t, "opencode")
	ctx := context.Background()

	t.Run("SPEC-Integrations-001-AC-17 OpenCode gets a plugin of AgentBell's own", func(t *testing.T) {
		for _, fx := range []setuptest.Fixture{
			{Name: "no plugins folder", Files: map[string][]byte{".config/opencode/opencode.jsonc": []byte("{}\n")}},
			{Name: "the user's own plugin", Files: map[string][]byte{".config/opencode/plugins/mine.js": testdata(t, "opencode/mine.js")}},
			{Name: "OPENCODE_CONFIG_DIR", Files: map[string][]byte{"oc/plugins/mine.js": testdata(t, "opencode/mine.js")}, Env: map[string]string{"OPENCODE_CONFIG_DIR": "$HOME/oc"}},
		} {
			t.Run(fx.Name, func(t *testing.T) { setuptest.Run(t, opencode, fx) })
		}
		home := t.TempDir()
		exe := `C:\Users\Jo"sé\agentbell.exe`
		changes, err := opencode.Install(ctx, system(home, map[string]string{"OPENCODE_CONFIG_DIR": filepath.Join(home, "oc")}), setup.HookCommand{Exe: exe})
		if err != nil || len(changes) != 1 || changes[0].Path != filepath.Join(home, "oc", "plugins", "agentbell.js") {
			t.Fatalf("Install: %v, changes %+v; want one change, the plugin in OPENCODE_CONFIG_DIR/plugins", err, changes)
		}
		after := string(changes[0].After)
		if !strings.HasPrefix(after, pluginLine) || !strings.Contains(after, `const exe = "C:\\Users\\Jo\"s\u00e9\\agentbell.exe";`) {
			t.Errorf("the plugin doesn't start with the D10 line or doesn't hold the path as an ASCII JSON string:\n%s", after)
		}
		for _, c := range after {
			if c > 0x7e || (c < 0x20 && c != '\n') {
				t.Fatalf("the plugin holds the character %q; want ASCII only", c)
			}
		}
	})

	t.Run("SPEC-Integrations-001-AC-18 the plugin's argument gives the session and the message", func(t *testing.T) {
		for _, tc := range []struct {
			payload string
			want    alert.Mapped
		}{
			{`{"session":"s","message":"Allow bash?"}`, alert.Mapped{Event: alert.EventWaiting, Session: "s", Message: "Allow bash?"}},
			{`not json`, alert.Mapped{Event: alert.EventWaiting}},
			{`{"session":7,"message":["x"]}`, alert.Mapped{Event: alert.EventWaiting}},
		} {
			if got, ok := opencode.Map(alert.HookInput{Event: alert.EventWaiting, Payload: []byte(tc.payload)}); !ok || got != tc.want {
				t.Errorf("Map of %s: %+v, %v; want %+v", tc.payload, got, ok, tc.want)
			}
		}
		if got, ok := opencode.Map(alert.HookInput{Event: alert.EventDone, Payload: []byte(`{"session":"s","message":"m"}`)}); !ok || got != (alert.Mapped{Event: alert.EventDone, Session: "s"}) {
			t.Errorf("Map of done: %+v, %v; want done with the session and no message", got, ok)
		}
	})
}

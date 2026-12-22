// SPDX-License-Identifier: MIT

package integrations_test

import (
	"context"
	"slices"
	"testing"

	"github.com/astro05/AgentBell/internal/integrations"
)

func TestHostAndOverlaps(t *testing.T) {
	t.Run("SPEC-Integrations-001-AC-05 Grok Build and Devin are the running Agent when their variables say so", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			env     map[string]string
			host    string
			session string
		}{
			{"GROK_SESSION_ID only", map[string]string{"GROK_SESSION_ID": "g1"}, "grok-build", "g1"},
			{"GROK_HOOK_EVENT only", map[string]string{"GROK_HOOK_EVENT": "Stop"}, "grok-build", ""},
			// Cursor's CLI and app: every hook they run, Claude Code's included, gets CURSOR_VERSION.
			{"CURSOR_VERSION only", map[string]string{"CURSOR_VERSION": "3.25.9", "CLAUDE_PROJECT_DIR": "/p"}, "grok-build", ""},
			{"DEVIN_PROJECT_DIR", map[string]string{"DEVIN_PROJECT_DIR": "/p"}, "devin", ""},
			{"nothing", nil, "", ""},
		} {
			for _, in := range integrations.All() {
				isHost, session := in.Host(func(name string) string { return tc.env[name] })
				if isHost != (in.AgentID() == tc.host) || (isHost && session != tc.session) {
					t.Errorf("%s: %s Host gives %v, session %q", tc.name, in.AgentID(), isHost, session)
				}
			}
		}
	})

	t.Run("SPEC-Integrations-001-AC-06 Grok Build and Devin run Claude Code's hooks unless told not to", func(t *testing.T) {
		ctx := context.Background()
		claude := []string{"claude-code"}
		for _, tc := range []struct {
			name        string
			files       map[string][]byte
			onPath      []string
			grok, devin []string
		}{
			{"no setting about it", map[string][]byte{".config/devin/config.json": []byte("{\"theme\": \"dark\"}\n")}, []string{"grok"}, claude, claude},
			{"set to run them", map[string][]byte{
				".grok/config.toml":         []byte("[compat.claude]\nhooks = true\n"),
				".config/devin/config.json": []byte("{\"read_config_from\": {\"claude\": true}}\n"),
			}, nil, claude, claude},
			{"set not to", map[string][]byte{
				".grok/config.toml":         []byte("[compat.claude]\nhooks = false\n"),
				".config/devin/config.json": []byte("{\n  // no Claude Code\n  \"read_config_from\": {\"claude\": false},\n}\n"),
			}, nil, nil, nil},
			// The desktop app runs only its own hooks: Grok Build needs AgentBell's.
			{"Grok Build's desktop app too", map[string][]byte{".cursor/cli-config.json": []byte("{}\n")}, []string{"grok"}, nil, claude},
			{"no Grok Build terminal UI", nil, nil, nil, claude},
		} {
			home := t.TempDir()
			put(t, home, tc.files)
			for _, in := range integrations.All() {
				got := in.Overlaps(ctx, system(home, nil, tc.onPath...))
				var want []string
				switch in.AgentID() {
				case "grok-build":
					want = tc.grok
				case "devin":
					want = tc.devin
				}
				if !slices.Equal(got, want) {
					t.Errorf("%s: %s Overlaps gives %q; want %q", tc.name, in.AgentID(), got, want)
				}
			}
		}
	})
}

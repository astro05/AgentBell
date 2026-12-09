// SPDX-License-Identifier: MIT

package integrations_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/setup"
)

// TestPlugins runs the plugins AgentBell writes in fake hosts with Node.js (E3): CI has Node;
// elsewhere the test is skipped without it.
func TestPlugins(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("Node.js isn't on PATH; the plugin tests need it")
		}
		t.Skip("Node.js isn't on PATH")
	}
	// A path with a quote, backslashes and a letter outside ASCII (EC-18).
	exe := `C:\Users\Jo"sé\agentbell.exe`
	for _, tc := range []struct{ name, id, test string }{
		{"SPEC-Integrations-001-AC-44 the OpenCode plugin in fake OpenCode 1 and 2 hosts", "opencode", "opencode_test.mjs"},
		{"SPEC-Integrations-001-AC-45 the Amp plugin in a fake Amp host", "amp", "amp_test.mjs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changes, err := integration(t, tc.id).Install(context.Background(), system(t.TempDir(), nil), setup.HookCommand{Exe: exe})
			if err != nil || len(changes) != 1 {
				t.Fatalf("Install: %v, %d changes; want the plugin", err, len(changes))
			}
			dir := t.TempDir()
			plugin := filepath.Join(dir, "agentbell.js")
			put(t, dir, map[string][]byte{"agentbell.js": changes[0].After, "package.json": []byte(`{"type": "module"}` + "\n")})
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			run := exec.CommandContext(ctx, node, "--test", filepath.Join("plugins", tc.test))
			run.Env = append(os.Environ(), "AGENTBELL_PLUGIN="+plugin, "AGENTBELL_EXE="+exe)
			if out, err := run.CombinedOutput(); err != nil {
				t.Errorf("node --test %s: %v\n%s", tc.test, err, out)
			}
		})
	}
}

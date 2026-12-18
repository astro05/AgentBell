// SPDX-License-Identifier: MIT

package integrations_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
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
	// Each runs the tests of the file whose names carry its AC.
	for _, tc := range []struct{ name, id, test, ac string }{
		{"SPEC-Integrations-001-AC-44 the OpenCode plugin in fake OpenCode 1 and 2 hosts", "opencode", "opencode_test.mjs", "AC-44"},
		{"SPEC-Integrations-001-AC-45 the Amp plugin in a fake Amp host", "amp", "amp_test.mjs", "AC-45"},
		{"SPEC-Integrations-001-AC-57 the OpenCode plugin reports running, and its before-tool hook decides nothing", "opencode", "opencode_test.mjs", "AC-57"},
		{"SPEC-Integrations-001-AC-57 the Amp plugin reports running, and its tool.call handler decides nothing", "amp", "amp_test.mjs", "AC-57"},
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
			run := exec.CommandContext(ctx, node, "--test", "--test-reporter=tap", "--test-name-pattern", "SPEC-Integrations-001-"+tc.ac+" ", filepath.Join("plugins", tc.test))
			run.Env = append(os.Environ(), "AGENTBELL_PLUGIN="+plugin, "AGENTBELL_EXE="+exe)
			if out, err := run.CombinedOutput(); err != nil {
				t.Errorf("node --test %s: %v\n%s", tc.test, err, out)
			} else if !bytes.Contains(out, []byte("# pass ")) || bytes.Contains(out, []byte("# pass 0\n")) {
				t.Errorf("node --test %s ran no test of %s:\n%s", tc.test, tc.ac, out)
			}
		})
	}
}

func TestPluginUpgrade(t *testing.T) {
	t.Run("SPEC-Integrations-001-AC-50 a plugin written by AgentBell v1.0.0 is outdated, and setup writes the current one", func(t *testing.T) {
		ctx := context.Background()
		for _, id := range []string{"opencode", "amp"} {
			in := integration(t, id)
			home := t.TempDir()
			sys := system(home, nil)
			exe := filepath.Join(t.TempDir(), "agentbell")
			if err := os.WriteFile(exe, nil, 0o755); err != nil {
				t.Fatal(err)
			}
			cmd := setup.HookCommand{Exe: exe}
			current, err := in.Install(ctx, sys, cmd)
			if err != nil || len(current) != 1 {
				t.Fatalf("%s: Install on an empty HOME: %v, %d changes; want the plugin", id, err, len(current))
			}
			// The plugin as v1.0.0 wrote it, next to a plugin of the user's.
			literal, _ := json.Marshal(exe)
			old := strings.Replace(string(testdata(t, id+"/agentbell-v1.0.0.js.tmpl")), "AGENTBELL_EXE", string(literal), 1)
			path := current[0].Path
			put(t, filepath.Dir(path), map[string][]byte{filepath.Base(path): []byte(old), "mine.js": testdata(t, id+"/mine.js")})
			before := tree(t, home)

			if st := in.Check(ctx, sys, cmd); st.State != setup.HookOutdated {
				t.Errorf("%s: Check of the v1.0.0 plugin is %q; want outdated", id, st.State)
			}
			// Until setup rewrites it, the v1.0.0 plugin still alerts: its JSON has no cwd (EC-26).
			if got, ok := in.Map(alert.HookInput{Event: alert.EventDone, Payload: []byte(`{"session":"s-1","message":""}`)}); !ok || got != (alert.Mapped{Event: alert.EventDone, Session: "s-1"}) {
				t.Errorf("%s: Map of the v1.0.0 plugin's JSON gives %+v, %v; want done in session s-1, no folder", id, got, ok)
			}
			changes, err := in.Install(ctx, sys, cmd)
			if err != nil || len(changes) != 1 || changes[0].Path != path || !bytes.Equal(changes[0].After, current[0].After) || !strings.Contains(string(changes[0].After), "cwd") {
				t.Fatalf("%s: Install over the v1.0.0 plugin: %v, %d changes; want the current plugin, which forwards cwd", id, err, len(changes))
			}
			for _, r := range edit.Apply(changes, edit.ApplyOptions{}) {
				if r.Err != nil {
					t.Fatalf("%s: applying setup: %v", id, r.Err)
				}
			}
			if st := in.Check(ctx, sys, cmd); st.State != setup.HookInstalled {
				t.Errorf("%s: Check after setup is %q; want installed", id, st.State)
			}
			after := tree(t, home)
			for name, b := range before {
				if name != path && after[name] != b {
					t.Errorf("%s: setup changed %s; want only the plugin changed", id, name)
				}
			}
			for name := range after {
				if _, was := before[name]; !was && !strings.HasPrefix(name, path) {
					t.Errorf("%s: setup added %s; want only the plugin changed", id, name)
				}
			}
		}
	})
}

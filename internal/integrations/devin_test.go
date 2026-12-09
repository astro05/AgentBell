// SPDX-License-Identifier: MIT

package integrations_test

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

func TestDevin(t *testing.T) {
	d := integration(t, "devin")
	ctx := context.Background()
	cmd := setup.HookCommand{Exe: goldenExe}
	// The config file as setuptest.Run's machine has it: %APPDATA% (unset there) on Windows.
	config := ".config/devin/config.json"
	if runtime.GOOS == "windows" {
		config = "AppData/Roaming/devin/config.json"
	}

	t.Run("SPEC-Integrations-001-AC-27 Devin's config.json, on Linux and on Windows", func(t *testing.T) {
		user := testdata(t, "devin/user-config.jsonc")
		for _, fx := range []setuptest.Fixture{
			{Name: "no config file", Files: map[string][]byte{filepath.ToSlash(filepath.Dir(config)) + "/sessions.db": []byte("x")}},
			{Name: "the user's settings and hooks", Files: map[string][]byte{config: user}},
			{Name: "APPDATA elsewhere on Windows", Files: map[string][]byte{"roam/devin/config.json": user, config: user}, Env: map[string]string{"APPDATA": "$HOME/roam"}},
			{Name: "broken config", Files: map[string][]byte{config: testdata(t, "devin/broken.json")}, WantChecks: []string{setuptest.CheckBroken}},
		} {
			t.Run(fx.Name, func(t *testing.T) { setuptest.Run(t, d, fx) })
		}
		home := t.TempDir()
		put(t, home, map[string][]byte{".config/devin/config.json": user})
		changes, err := d.Install(ctx, system(home, nil), cmd)
		if err != nil || len(changes) != 1 || changes[0].Path != filepath.Join(home, ".config", "devin", "config.json") {
			t.Fatalf("Install on Linux: %v, changes %+v; want one change of ~/.config/devin/config.json", err, changes)
		}
		golden(t, "devin/after-user-config.jsonc", changes[0].After)

		put(t, home, map[string][]byte{"Roaming/devin/config.json": user})
		windows := system(home, map[string]string{"APPDATA": filepath.Join(home, "Roaming")})
		windows.GOOS = "windows"
		changes, err = d.Install(ctx, windows, cmd)
		if err != nil || len(changes) != 1 || changes[0].Path != filepath.Join(home, "Roaming", "devin", "config.json") {
			t.Fatalf("Install on Windows: %v, changes %+v; want %%APPDATA%%\\devin\\config.json", err, changes)
		}
		golden(t, "devin/after-user-config.jsonc", changes[0].After)
	})

	t.Run("SPEC-Integrations-001-AC-28 Devin's hook calls", func(t *testing.T) {
		events := map[string]alert.Event{"stop.json": alert.EventDone, "permission-request.json": alert.EventWaiting}
		mapAll(t, d, "devin", map[string]alert.Mapped{
			"stop.json":               {Event: alert.EventDone, Session: "dv-1"},
			"permission-request.json": {Event: alert.EventWaiting, Session: "dv-1"},
		}, func(file string) alert.Event { return events[file] })
		if found := d.Detect(ctx, system(t.TempDir(), nil, "devin")); !found.Installed || found.Version != "9.9.9 (devin --version)" {
			t.Errorf("Detect with devin on PATH: %+v", found)
		}
	})
}

// SPDX-License-Identifier: MIT

package integrations_test

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

func TestKiro(t *testing.T) {
	k := integration(t, "kiro")
	ctx := context.Background()
	cmd := setup.HookCommand{Exe: goldenExe}

	t.Run("SPEC-Integrations-001-AC-29 Kiro gets a hook file of AgentBell's own", func(t *testing.T) {
		team := testdata(t, "kiro/team.json")
		for _, fx := range []setuptest.Fixture{
			{Name: "no hooks folder", Files: map[string][]byte{".kiro/settings/cli.json": []byte("{}\n")}},
			{Name: "the user's own hook file", Files: map[string][]byte{".kiro/hooks/team.json": team}},
		} {
			t.Run(fx.Name, func(t *testing.T) { setuptest.Run(t, k, fx) })
		}
		home := t.TempDir()
		put(t, home, map[string][]byte{".kiro/hooks/team.json": team})
		changes, err := k.Install(ctx, system(home, nil), cmd)
		if err != nil || len(changes) != 1 || changes[0].Path != filepath.Join(home, ".kiro", "hooks", "agentbell.json") {
			t.Fatalf("Install: %v, changes %+v; want one change, the own file", err, changes)
		}
		golden(t, "kiro/agentbell.json", changes[0].After)
	})

	t.Run("SPEC-Integrations-001-AC-30 Kiro's version note and hook calls", func(t *testing.T) {
		home := t.TempDir()
		sys := system(home, nil)
		changes, err := k.Install(ctx, sys, cmd)
		if err != nil {
			t.Fatal(err)
		}
		applied(t, changes)
		if st := k.Check(ctx, sys, cmd); st.State != setup.HookInstalled || !slices.Equal(st.Notes, []string{"Permission alerts need Kiro IDE 1.4.236+ or Kiro CLI 3.4.0+"}) {
			t.Errorf("after setup Check is %q with notes %q; want installed and the version note", st.State, st.Notes)
		}
		events := map[string]alert.Event{"stop.json": alert.EventDone, "permission-request.json": alert.EventWaiting}
		mapAll(t, k, "kiro", map[string]alert.Mapped{
			"stop.json":               {Event: alert.EventDone, Session: "kr-1"},
			"permission-request.json": {Event: alert.EventWaiting, Session: "kr-1"},
		}, func(file string) alert.Event { return events[file] })
		if found := k.Detect(ctx, system(t.TempDir(), nil, "kiro-cli")); !found.Installed || found.Version != "9.9.9 (kiro-cli --version)" {
			t.Errorf("Detect with kiro-cli on PATH: %+v", found)
		}
		if found := k.Detect(ctx, system(t.TempDir(), nil, "kiro")); !found.Installed {
			t.Errorf("Detect with kiro on PATH: %+v", found)
		}
		if found := k.Detect(ctx, sys); !found.Installed {
			t.Errorf("Detect with ~/.kiro: %+v", found)
		}
	})
}

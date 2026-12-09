// SPDX-License-Identifier: MIT

package integrations_test

import (
	"context"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
)

func TestUnsupported(t *testing.T) {
	roo, zed := integration(t, "roo-code"), integration(t, "zed")
	ctx := context.Background()

	t.Run("SPEC-Integrations-001-AC-02 Roo Code and Zed are listed with the reason, and nothing is written", func(t *testing.T) {
		home := t.TempDir()
		put(t, home, map[string][]byte{".vscode/extensions/rooveterinaryinc.roo-cline-3.54.0/package.json": []byte("{}\n")})
		sys := system(home, nil)
		if found := roo.Detect(ctx, sys); !found.Installed {
			t.Errorf("Roo Code with its extension folder: %+v; want installed", found)
		}
		if found := zed.Detect(ctx, sys); found.Installed {
			t.Errorf("Zed without its folder or program: %+v; want not installed", found)
		}
		reasons := map[string]string{
			"roo-code": "Roo Code has no hook mechanism, and its extension is no longer maintained. Turn on its own sound notifications in Roo Code's settings.",
			"zed":      `Zed has no hook mechanism. Set agent.notify_when_agent_waiting to "always" and agent.play_sound_when_agent_done to "always" in Zed's settings.`,
		}
		for _, in := range []setup.Integration{roo, zed} {
			if changes, err := in.Install(ctx, sys, setup.HookCommand{Exe: goldenExe}); err != nil || len(changes) != 0 {
				t.Errorf("%s Install: %v, %d changes; want none", in.AgentID(), err, len(changes))
			}
			if changes, err := in.Remove(ctx, sys); err != nil || len(changes) != 0 {
				t.Errorf("%s Remove: %v, %d changes; want none", in.AgentID(), err, len(changes))
			}
			if st := in.Check(ctx, sys, setup.HookCommand{Exe: goldenExe}); st.State != setup.HookUnsupported {
				t.Errorf("%s Check: %q; want unsupported", in.AgentID(), st.State)
			}
			if _, ok := in.Map(alert.HookInput{Event: alert.EventDone}); ok {
				t.Errorf("%s Map gives an Alert", in.AgentID())
			}
			if in.Unsupported() != reasons[in.AgentID()] || in.Tier() != setup.TierUnsupported {
				t.Errorf("%s: reason %q, tier %q; want %q, unsupported", in.AgentID(), in.Unsupported(), in.Tier(), reasons[in.AgentID()])
			}
		}
	})
}

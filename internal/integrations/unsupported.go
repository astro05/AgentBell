// SPDX-License-Identifier: MIT

package integrations

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// unsupported is an Agent without a hook mechanism: status and the picker list it with the
// reason, and nothing is ever written for it (G3).
type unsupported struct {
	id, name, reason string
	detect           func(ctx context.Context, sys setup.System) setup.Detection
}

func (u unsupported) AgentID() string     { return u.id }
func (u unsupported) AgentName() string   { return u.name }
func (unsupported) Tier() setup.Tier      { return setup.TierUnsupported }
func (u unsupported) Unsupported() string { return u.reason }

func (unsupported) Host(func(string) string) (isHost bool, session string) { return false, "" }

func (unsupported) Map(alert.HookInput) (alert.Mapped, bool) { return alert.Mapped{}, false }

func (u unsupported) Detect(ctx context.Context, sys setup.System) setup.Detection {
	return u.detect(ctx, sys)
}

func (unsupported) Install(context.Context, setup.System, setup.HookCommand) ([]edit.Change, error) {
	return nil, nil
}

func (unsupported) Remove(context.Context, setup.System) ([]edit.Change, error) { return nil, nil }

func (unsupported) Check(context.Context, setup.System, setup.HookCommand) setup.HookStatus {
	return setup.HookStatus{State: setup.HookUnsupported, Events: map[alert.Event]setup.HookState{}}
}

func (unsupported) Overlaps(context.Context, setup.System) []string         { return nil }
func (unsupported) OwnNotifications(context.Context, setup.System) []string { return nil }

// rooCode is Roo Code. Checked on 2026-12-09: it never had hooks, and its extension was shut
// down on 2026-05-15 (Q11).
var rooCode = unsupported{
	id:     "roo-code",
	name:   "Roo Code",
	reason: "Roo Code has no hook mechanism, and its extension is no longer maintained. Turn on its own sound notifications in Roo Code's settings.",
	detect: func(_ context.Context, sys setup.System) setup.Detection {
		extensions := filepath.Join(sys.Home, ".vscode", "extensions")
		entries, _ := sys.ReadDir(extensions)
		for _, e := range entries {
			if e.IsDir() && strings.HasPrefix(strings.ToLower(e.Name()), "rooveterinaryinc.roo-cline-") {
				return setup.Detection{Installed: true, Evidence: filepath.Join(extensions, e.Name()) + " exists"}
			}
		}
		return setup.Detection{}
	},
}

// zed is Zed. Checked against Zed 1.31.0 on 2026-12-09: no hooks for its agent; its own
// notification settings take "always" or "never", and "never", "when_hidden" or "always" (Q11).
var zed = unsupported{
	id:     "zed",
	name:   "Zed",
	reason: `Zed has no hook mechanism. Set agent.notify_when_agent_waiting to "always" and agent.play_sound_when_agent_done to "always" in Zed's settings.`,
	detect: func(ctx context.Context, sys setup.System) setup.Detection {
		dirs := []string{filepath.Join(sys.Home, ".config", "zed")}
		if sys.GOOS == "windows" {
			appData := sys.Getenv("APPDATA")
			if appData == "" {
				appData = filepath.Join(sys.Home, "AppData", "Roaming")
			}
			dirs = append(dirs, filepath.Join(appData, "Zed"))
		}
		return detectDir(ctx, sys, "zed", nil, dirs...)
	},
}

// SPDX-License-Identifier: MIT

package integrations

import (
	"context"
	"path/filepath"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// devin is Devin (the Devin CLI). Checked against Devin v3000.16.16, its hooks and configuration
// documentation and its changelog on 2026-12-09: hooks live in config.json (comments allowed) as
// groups under hooks.<Event>, "timeout" in seconds; there is no event for a notification or an
// error; DEVIN_PROJECT_DIR is set for every hook; read_config_from.claude, true unless false, makes
// Devin also run the hooks of Claude Code's settings (D7, Q10).
type devin struct{}

const devinID = "devin"

func (devin) AgentID() string     { return devinID }
func (devin) AgentName() string   { return "Devin" }
func (devin) Tier() setup.Tier    { return setup.TierShould }
func (devin) Unsupported() string { return "" }

// Host: Devin is the running Agent when DEVIN_PROJECT_DIR is set (D7).
func (devin) Host(getenv func(string) string) (isHost bool, session string) {
	return getenv("DEVIN_PROJECT_DIR") != "", ""
}

func (devin) OwnNotifications(context.Context, setup.System) []string { return nil }

func (devin) Map(in alert.HookInput) (alert.Mapped, bool) {
	return withFolder(sharedMap(in), in, "DEVIN_PROJECT_DIR"), true
}

// dir is Devin's config folder: %APPDATA%\devin on Windows, ~/.config/devin elsewhere.
func (devin) dir(sys setup.System) string {
	if sys.GOOS == "windows" {
		appData := sys.Getenv("APPDATA")
		if appData == "" {
			appData = filepath.Join(sys.Home, "AppData", "Roaming")
		}
		return filepath.Join(appData, "devin")
	}
	return filepath.Join(sys.Home, ".config", "devin")
}

func (d devin) file(sys setup.System) string { return filepath.Join(d.dir(sys), "config.json") }

func (d devin) Detect(ctx context.Context, sys setup.System) setup.Detection {
	return detectDir(ctx, sys, "devin", []string{"devin", "--version"}, d.dir(sys))
}

// Overlaps: Devin runs Claude Code's hooks unless its config sets read_config_from.claude to
// false (D7).
func (d devin) Overlaps(_ context.Context, sys setup.System) []string {
	if isFalse(setting(settings(sys, d.file(sys)), "read_config_from", "claude")) {
		return nil
	}
	return []string{claudeCodeID}
}

// devinTimeout is how long Devin lets the Hook run, in seconds.
const devinTimeout = 10

var devinGroups = hookGroups{
	id:     devinID,
	format: edit.FormatJSONC,
	lists: []hookList{
		{alert.EventDone, "Stop", "", false},
		{alert.EventWaiting, "PermissionRequest", "", false},
		// The start hooks (SPEC-Integrations-001 D16): the prompt, and every tool call, no matcher.
		{alert.EventRunning, "UserPromptSubmit", "", false},
		{alert.EventRunning, "PreToolUse", "", false},
	},
	entry: func(cmd setup.HookCommand, l hookList) []byte {
		return compact(hookGroup{Hooks: []groupHook{{Type: "command", Command: cmd.Line(devinID, l.event), Timeout: devinTimeout}}})
	},
}

func (d devin) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	change, err := devinGroups.install(sys, d.file(sys), cmd)
	return one(change), err
}

func (d devin) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	change, err := devinGroups.remove(sys, d.file(sys))
	return one(change), err
}

func (d devin) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	return devinGroups.check(sys, d.file(sys), cmd)
}

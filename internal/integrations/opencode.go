// SPDX-License-Identifier: MIT

package integrations

import (
	"context"
	"path/filepath"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// opencode is OpenCode, versions 1 and 2. Checked against OpenCode 2.5.0, 1.19.6, their plugin
// documentation and source on 2026-12-09: a plugin is a file in <config>/plugins, loaded at
// start; one default export serves both, OpenCode 2 calling setup(ctx) and subscribing to events,
// OpenCode 1 (from 1.18.29) calling server(input) and getting every event; subagents' sessions
// have a parent, looked up through the session API; OPENCODE_CONFIG_DIR, else
// $XDG_CONFIG_HOME/opencode, else ~/.config/opencode, on Windows too (Q8).
type opencode struct{}

const opencodeID = "opencode"

func (opencode) AgentID() string     { return opencodeID }
func (opencode) AgentName() string   { return "OpenCode" }
func (opencode) Tier() setup.Tier    { return setup.TierMust }
func (opencode) Unsupported() string { return "" }

// Host is never true: the plugin runs inside OpenCode, and passes no environment of OpenCode's.
func (opencode) Host(func(string) string) (isHost bool, session string) { return false, "" }

func (opencode) Overlaps(context.Context, setup.System) []string         { return nil }
func (opencode) OwnNotifications(context.Context, setup.System) []string { return nil }

func (opencode) Map(in alert.HookInput) (alert.Mapped, bool) { return pluginMap(in), true }

// dir is OpenCode's config folder.
func (opencode) dir(sys setup.System) string {
	if dir := sys.Getenv("OPENCODE_CONFIG_DIR"); dir != "" {
		return dir
	}
	if config := sys.Getenv("XDG_CONFIG_HOME"); config != "" {
		return filepath.Join(config, "opencode")
	}
	return filepath.Join(sys.Home, ".config", "opencode")
}

func (o opencode) file(sys setup.System) string {
	return filepath.Join(o.dir(sys), "plugins", "agentbell.js")
}

func (o opencode) Detect(ctx context.Context, sys setup.System) setup.Detection {
	return detectDir(ctx, sys, "opencode", []string{"opencode", "--version"}, o.dir(sys))
}

const opencodeRestartNote = "Restart OpenCode to load the plugin"

var opencodeOwn = ownFile{
	events: []alert.Event{alert.EventDone, alert.EventWaiting, alert.EventError},
	hooks: []string{
		"session done plugin: notify --agent opencode --event done",
		"permission and question plugin: notify --agent opencode --event waiting",
		"session error plugin: notify --agent opencode --event error",
	},
	notes: []string{opencodeRestartNote},
	stale: pluginStale,
}

func (o opencode) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	return opencodeOwn.install(sys, o.file(sys), plugin("opencode.js.tmpl", cmd.Exe))
}

func (o opencode) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	return opencodeOwn.remove(sys, o.file(sys))
}

func (o opencode) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	return opencodeOwn.check(sys, o.file(sys), plugin("opencode.js.tmpl", cmd.Exe))
}

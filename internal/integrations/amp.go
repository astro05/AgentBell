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

// amp is Amp. Checked against Amp 0.0.1796803249, its plugin API (@ampcode/plugin) and settings
// documentation on 2026-12-09: plugins are .js or .ts files in $XDG_CONFIG_HOME/amp/plugins, else
// ~/.config/amp/plugins (on Windows too), run on Bun, loaded at start or when the configuration
// is reloaded; agent.end carries status done, error or cancelled and the thread's id, and its
// handler returns nothing; there is no event for waiting; amp.notifications.enabled, in
// settings.json or settings.jsonc, is on unless false (Q11).
type amp struct{}

const ampID = "amp"

func (amp) AgentID() string     { return ampID }
func (amp) AgentName() string   { return "Amp" }
func (amp) Tier() setup.Tier    { return setup.TierShould }
func (amp) Unsupported() string { return "" }

// Host is never true: the plugin runs inside Amp, and passes no environment of Amp's.
func (amp) Host(func(string) string) (isHost bool, session string) { return false, "" }

func (amp) Overlaps(context.Context, setup.System) []string { return nil }

func (amp) Map(in alert.HookInput) (alert.Mapped, bool) { return pluginMap(in), true }

// dir is Amp's config folder.
func (amp) dir(sys setup.System) string {
	if config := sys.Getenv("XDG_CONFIG_HOME"); config != "" {
		return filepath.Join(config, "amp")
	}
	return filepath.Join(sys.Home, ".config", "amp")
}

func (a amp) file(sys setup.System) string {
	return filepath.Join(a.dir(sys), "plugins", "agentbell.js")
}

func (a amp) Detect(ctx context.Context, sys setup.System) setup.Detection {
	return detectDir(ctx, sys, "amp", []string{"amp", "--version"}, a.dir(sys))
}

// OwnNotifications: Amp plays its own sounds unless amp.notifications.enabled is false.
func (a amp) OwnNotifications(_ context.Context, sys setup.System) []string {
	if !present(sys, "amp", a.dir(sys)) {
		return nil
	}
	for _, name := range []string{"settings.json", "settings.jsonc"} {
		if isFalse(setting(settings(sys, filepath.Join(a.dir(sys), name)), "amp.notifications.enabled")) {
			return nil
		}
	}
	return []string{"Amp amp.notifications.enabled"}
}

const ampRestartNote = "Restart Amp, or reload its configuration, to load the plugin"

var ampOwn = ownFile{
	events: []alert.Event{alert.EventDone, alert.EventError, alert.EventRunning},
	hooks: []string{
		"agent.end plugin: " + strings.Join(alert.NotifyArgs(ampID, ""), " "),
		"agent.start plugin: " + strings.Join(alert.NotifyArgs(ampID, alert.EventRunning), " "),
		"tool.call plugin: " + strings.Join(alert.NotifyArgs(ampID, alert.EventRunning), " "),
	},
	notes: []string{ampRestartNote},
	stale: pluginStale,
}

func (a amp) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	return ampOwn.install(sys, a.file(sys), plugin("amp.js.tmpl", cmd.Exe))
}

func (a amp) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	return ampOwn.remove(sys, a.file(sys))
}

func (a amp) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	return ampOwn.check(sys, a.file(sys), plugin("amp.js.tmpl", cmd.Exe))
}

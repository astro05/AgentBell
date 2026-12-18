// SPDX-License-Identifier: MIT

package integrations

import (
	"context"
	"path/filepath"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// claudeCode is Claude Code. Checked against Claude Code 2.1.311 and its hooks and settings
// documentation on 2026-12-09: a command hook may name a program and its arguments ("command" with "args"), which
// Claude Code runs without a shell; "async" and "timeout" (seconds) are per hook; a matcher lists
// the notification types, separated by |; settings are read again when the file changes.
// UserPromptSubmit and PreToolUse checked against the hooks reference on 2026-12-18: a hook that
// prints nothing and exits 0 decides nothing, and an "async" one doesn't hold up the tool.
type claudeCode struct{}

const claudeCodeID = "claude-code"

func (claudeCode) AgentID() string     { return claudeCodeID }
func (claudeCode) AgentName() string   { return "Claude Code" }
func (claudeCode) Tier() setup.Tier    { return setup.TierMust }
func (claudeCode) Unsupported() string { return "" }

// Host is never true: Claude Code sets nothing in a Hook's environment that only it would.
func (claudeCode) Host(func(string) string) (isHost bool, session string) { return false, "" }

func (claudeCode) Overlaps(context.Context, setup.System) []string         { return nil }
func (claudeCode) OwnNotifications(context.Context, setup.System) []string { return nil }

// Map takes the Event from the Hook itself, and from the payload the session and, when Claude
// Code waits for the user, what it asks.
func (claudeCode) Map(in alert.HookInput) (alert.Mapped, bool) {
	return withFolder(sharedMap(in), in, "CLAUDE_PROJECT_DIR"), true
}

// dir is Claude Code's config folder.
func (claudeCode) dir(sys setup.System) string {
	if dir := sys.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}
	return filepath.Join(sys.Home, ".claude")
}

// file is the settings file of the user, the one the Hooks go into.
func (c claudeCode) file(sys setup.System) string { return filepath.Join(c.dir(sys), "settings.json") }

func (c claudeCode) Detect(ctx context.Context, sys setup.System) setup.Detection {
	if _, err := sys.LookPath("claude"); err == nil {
		return setup.Detection{Installed: true, Evidence: "claude on PATH", Version: sys.Version(ctx, []string{"claude", "--version"})}
	}
	if info, err := sys.Stat(c.dir(sys)); err == nil && info.IsDir() {
		return setup.Detection{Installed: true, Evidence: c.dir(sys) + " exists"}
	}
	return setup.Detection{}
}

// How long Claude Code lets the Hook run, in seconds. AgentBell is back within a second; this
// only bounds a call that hangs.
const claudeCodeTimeout = 10

// claudeCodeGroups are the lists of Claude Code's settings that the Hooks go into, one per Event.
var claudeCodeGroups = hookGroups{
	id: claudeCodeID,
	lists: []hookList{
		{alert.EventDone, "Stop", "", false},
		// idle_prompt is left out: it repeats the end of the turn a minute later.
		{alert.EventWaiting, "Notification", "permission_prompt|elicitation_dialog|agent_needs_input", false},
		{alert.EventError, "StopFailure", "", false},
		// The start hooks (D16): the prompt, and every tool call, which is also how a Session
		// leaves waiting once the user has granted a permission.
		{alert.EventRunning, "UserPromptSubmit", "", false},
		{alert.EventRunning, "PreToolUse", "", false},
	},
	entry: func(cmd setup.HookCommand, l hookList) []byte {
		argv := cmd.Argv(claudeCodeID, l.event)
		return compact(hookGroup{Matcher: l.matcher, Hooks: []groupHook{{
			Type: "command", Command: argv[0], Args: argv[1:], Async: true, Timeout: claudeCodeTimeout,
		}}})
	},
}

func (c claudeCode) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	change, err := claudeCodeGroups.install(sys, c.file(sys), cmd)
	return one(change), err
}

func (c claudeCode) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	change, err := claudeCodeGroups.remove(sys, c.file(sys))
	return one(change), err
}

func (c claudeCode) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	return claudeCodeGroups.check(sys, c.file(sys), cmd)
}

// one is a list of the change, or none.
func one(change *edit.Change) []edit.Change {
	if change == nil {
		return nil
	}
	return []edit.Change{*change}
}

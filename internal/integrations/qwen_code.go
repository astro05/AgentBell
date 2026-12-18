// SPDX-License-Identifier: MIT

package integrations

import (
	"context"
	"path/filepath"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// qwenCode is Qwen Code. Checked against Qwen Code 0.29.7, its hooks documentation and its source
// on 2026-12-09: user hooks live in settings.json (comments allowed) as Claude Code's groups;
// "timeout" is in seconds; the notification types are permission_prompt, idle_prompt and
// auth_success; hooks are read when Qwen Code starts (or when /hooks is opened); a top-level
// disableAllHooks = true turns every hook off; commands run through cmd.exe on Windows (Q7).
type qwenCode struct{}

const qwenCodeID = "qwen-code"

func (qwenCode) AgentID() string     { return qwenCodeID }
func (qwenCode) AgentName() string   { return "Qwen Code" }
func (qwenCode) Tier() setup.Tier    { return setup.TierShould }
func (qwenCode) Unsupported() string { return "" }

// Host is never true: Qwen Code sets nothing in a Hook's environment that only it would.
func (qwenCode) Host(func(string) string) (isHost bool, session string) { return false, "" }

func (qwenCode) Overlaps(context.Context, setup.System) []string { return nil }

func (qwenCode) Map(in alert.HookInput) (alert.Mapped, bool) {
	return withFolder(sharedMap(in), in, "QWEN_PROJECT_DIR"), true
}

func (qwenCode) dir(sys setup.System) string {
	if dir := sys.Getenv("QWEN_HOME"); dir != "" {
		return dir
	}
	return filepath.Join(sys.Home, ".qwen")
}

func (q qwenCode) file(sys setup.System) string { return filepath.Join(q.dir(sys), "settings.json") }

func (q qwenCode) Detect(ctx context.Context, sys setup.System) setup.Detection {
	return detectDir(ctx, sys, "qwen", []string{"qwen", "--version"}, q.dir(sys))
}

// qwenTimeout is how long Qwen Code lets the Hook run, in seconds.
const qwenTimeout = 10

var qwenGroups = hookGroups{
	id:     qwenCodeID,
	format: edit.FormatJSONC,
	lists: []hookList{
		{alert.EventDone, "Stop", "", false},
		// idle_prompt is left out: it repeats the end of the turn (D4).
		{alert.EventWaiting, "Notification", "permission_prompt", false},
		{alert.EventError, "StopFailure", "", false},
		// The start hooks (SPEC-Integrations-001 D16): the prompt, and every tool call, no matcher.
		{alert.EventRunning, "UserPromptSubmit", "", false},
		{alert.EventRunning, "PreToolUse", "", false},
	},
	entry: func(cmd setup.HookCommand, l hookList) []byte {
		return compact(hookGroup{Matcher: l.matcher, Hooks: []groupHook{{Type: "command", Command: cmd.Line(qwenCodeID, l.event), Timeout: qwenTimeout}}})
	},
}

func (q qwenCode) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	change, err := qwenGroups.install(sys, q.file(sys), cmd)
	return one(change), err
}

func (q qwenCode) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	change, err := qwenGroups.remove(sys, q.file(sys))
	return one(change), err
}

const (
	qwenRestartNote  = "Restart Qwen Code to load the hook"
	qwenHooksOffNote = "Qwen Code runs no hooks while disableAllHooks is true"
)

func (q qwenCode) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	st := qwenGroups.check(sys, q.file(sys), cmd)
	if st.State != setup.HookAbsent && st.State != setup.HookBlocked {
		st.Notes = append(st.Notes, qwenRestartNote)
	}
	if st.State != setup.HookBlocked && isTrue(setting(settings(sys, q.file(sys)), "disableAllHooks")) {
		st.Notes = append(st.Notes, qwenHooksOffNote)
	}
	return st
}

// OwnNotifications reads general.terminalBell, which is on unless false.
func (q qwenCode) OwnNotifications(ctx context.Context, sys setup.System) []string {
	if !present(sys, "qwen", q.dir(sys)) || isFalse(setting(settings(sys, q.file(sys)), "general", "terminalBell")) {
		return nil
	}
	return []string{"Qwen Code general.terminalBell"}
}

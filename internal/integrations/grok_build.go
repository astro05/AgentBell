// SPDX-License-Identifier: MIT

package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// grokBuild is Grok Build: its terminal UI (grok, formerly Cursor CLI) and its desktop app
// (formerly the Cursor editor). Checked against the TUI 2.0.13, the Agents Window 3.31 and their
// hooks documentation on 2026-12-09: the TUI reads every *.json of $GROK_HOME/hooks in Claude
// Code's grouped form, and by default also Claude Code's settings and ~/.cursor/hooks.json
// ([compat.claude] and [compat.cursor] hooks in config.toml); it sets GROK_SESSION_ID and
// GROK_HOOK_EVENT for a hook; its Stop also fires at the end of a session with a reason other
// than end_turn, and for subagents with subagentType. The desktop app reads ~/.cursor/hooks.json,
// version 1, whose stop hook has a status (completed, aborted, error) and no event for waiting
// (D6, Q8).
type grokBuild struct{}

const grokBuildID = "grok-build"

func (grokBuild) AgentID() string     { return grokBuildID }
func (grokBuild) AgentName() string   { return "Grok Build" }
func (grokBuild) Tier() setup.Tier    { return setup.TierMust }
func (grokBuild) Unsupported() string { return "" }

// Host: the TUI sets GROK_SESSION_ID and GROK_HOOK_EVENT for every hook it runs, its own and
// those of Claude Code and the desktop app. The desktop app and the cursor-agent CLI set neither:
// they give every hook they run, Claude Code's included, CURSOR_VERSION, and name the session
// in the payload only (D6; read in cursor-agent 2026.12.15 and the app 3.25.9 on 2026-12-22).
func (grokBuild) Host(getenv func(string) string) (isHost bool, session string) {
	session = getenv("GROK_SESSION_ID")
	return session != "" || getenv("GROK_HOOK_EVENT") != "" || getenv("CURSOR_VERSION") != "", session
}

// Map: a Stop at the end of a session (a reason other than end_turn), a subagent's event, and a
// turn the user aborted give no Alert; the desktop app's status decides between done and error.
func (grokBuild) Map(in alert.HookInput) (alert.Mapped, bool) {
	out := withFolder(sharedMap(in), in, "GROK_WORKSPACE_ROOT", "CURSOR_PROJECT_DIR")
	if out.Event == alert.EventRunning {
		// The filters below are the done, waiting and error Hooks' (D18).
		return out, true
	}
	var p struct {
		Status       string `json:"status"`
		Reason       string `json:"reason"`
		SubagentType any    `json:"subagentType"`
	}
	if json.Unmarshal(in.Payload, &p) != nil {
		return out, true
	}
	if sub, _ := p.SubagentType.(string); sub != "" {
		return alert.Mapped{}, false
	}
	if out.Event == alert.EventDone && p.Reason != "" && p.Reason != "end_turn" {
		return alert.Mapped{}, false
	}
	switch strings.ToLower(p.Status) {
	case "aborted":
		return alert.Mapped{}, false
	case "error":
		// Also for a Hook that says done: the desktop app runs Claude Code's Stop hook for the
		// same stop, and the two must agree.
		if in.Event == "" || in.Event == alert.EventDone {
			out.Event = alert.EventError
		}
	}
	return out, true
}

// tuiDir is the TUI's home folder; desktopDir the desktop app's.
func (grokBuild) tuiDir(sys setup.System) string {
	if dir := sys.Getenv("GROK_HOME"); dir != "" {
		return dir
	}
	return filepath.Join(sys.Home, ".grok")
}

func (grokBuild) desktopDir(sys setup.System) string { return filepath.Join(sys.Home, ".cursor") }

func (g grokBuild) tuiFile(sys setup.System) string {
	return filepath.Join(g.tuiDir(sys), "hooks", "agentbell.json")
}

func (g grokBuild) desktopFile(sys setup.System) string {
	return filepath.Join(g.desktopDir(sys), "hooks.json")
}

// tui and desktop say whether each part is on this machine; tui runs no program.
func (g grokBuild) tui(sys setup.System) bool {
	return present(sys, "grok", g.tuiDir(sys)) || present(sys, "cursor-agent")
}

func (g grokBuild) desktop(sys setup.System) bool {
	info, err := sys.Stat(g.desktopDir(sys))
	return err == nil && info.IsDir()
}

func (g grokBuild) Detect(ctx context.Context, sys setup.System) setup.Detection {
	if found := detectDir(ctx, sys, "grok", []string{"grok", "--version"}, g.tuiDir(sys)); found.Installed {
		return found
	}
	if found := detectDir(ctx, sys, "cursor-agent", nil); found.Installed {
		return found
	}
	if g.desktop(sys) {
		return setup.Detection{Installed: true, Evidence: g.desktopDir(sys) + " exists"}
	}
	return setup.Detection{}
}

// Overlaps: the TUI runs Claude Code's hooks unless its config.toml sets [compat.claude] hooks
// to false. The desktop app doesn't, so with it on this machine Grok Build needs its own Hooks
// (D6).
func (g grokBuild) Overlaps(_ context.Context, sys setup.System) []string {
	if !g.tui(sys) || g.desktop(sys) {
		return nil
	}
	b, err := sys.File(filepath.Join(g.tuiDir(sys), "config.toml"))
	if err == nil && b != nil {
		var cfg struct {
			Compat struct {
				Claude struct {
					Hooks *bool `toml:"hooks"`
				} `toml:"claude"`
			} `toml:"compat"`
		}
		if toml.Unmarshal(b, &cfg) == nil && cfg.Compat.Claude.Hooks != nil && !*cfg.Compat.Claude.Hooks {
			return nil
		}
	}
	return []string{claudeCodeID}
}

func (grokBuild) OwnNotifications(context.Context, setup.System) []string { return nil }

// grokHooks are the TUI file's lists: Grok's hook event, the Event, and the matcher.
var grokHooks = []hookList{
	{alert.EventDone, "Stop", "", false},
	{alert.EventWaiting, "Notification", "permission_prompt", false},
	{alert.EventError, "StopFailure", "", false},
	// The start hooks (SPEC-Integrations-001 D16): the prompt, and every tool call, no matcher.
	{alert.EventRunning, "UserPromptSubmit", "", false},
	{alert.EventRunning, "PreToolUse", "", false},
}

// tuiContent is AgentBell's own file for the TUI.
func (grokBuild) tuiContent(cmd setup.HookCommand) []byte {
	var out bytes.Buffer
	out.WriteString("{\n  \"hooks\": {\n")
	for i, l := range grokHooks {
		group := hookGroup{Matcher: l.matcher, Hooks: []groupHook{{Type: "command", Command: cmd.Line(grokBuildID, l.event)}}}
		out.WriteString("    " + string(compact(l.name)) + ": [ " + string(compact(group)) + " ]")
		if i < len(grokHooks)-1 {
			out.WriteString(",")
		}
		out.WriteString("\n")
	}
	out.WriteString("  }\n}\n")
	return out.Bytes()
}

var grokTUIOwn = func() ownFile {
	o := ownFile{}
	for _, l := range grokHooks {
		if !slices.Contains(o.events, l.event) {
			o.events = append(o.events, l.event)
		}
		o.hooks = append(o.hooks, l.name+" hook: "+strings.Join(alert.NotifyArgs(grokBuildID, l.event), " "))
	}
	return o
}()

// grokDesktop is AgentBell's entries in the desktop app's hooks.json: one stop hook that names no
// Event, and the two start hooks (D21). The app has no event for a question: none is made up from
// preToolUse, which runs before every tool.
var grokDesktop = hookGroups{
	id:   grokBuildID,
	flat: true,
	lists: []hookList{
		{alert.EventDone, "stop", "", true},
		{alert.EventRunning, "beforeSubmitPrompt", "", false},
		{alert.EventRunning, "preToolUse", "", false},
	},
	entry: func(cmd setup.HookCommand, l hookList) []byte {
		return compact(groupHook{Command: cmd.Line(grokBuildID, l.arg())})
	},
	seed: []byte("{\n  \"version\": 1\n}\n"),
}

func (g grokBuild) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	var changes []edit.Change
	if g.tui(sys) {
		change, err := grokTUIOwn.install(sys, g.tuiFile(sys), g.tuiContent(cmd))
		if err != nil {
			return nil, err
		}
		changes = append(changes, change...)
	}
	if g.desktop(sys) {
		change, err := grokDesktop.install(sys, g.desktopFile(sys), cmd)
		if err != nil {
			return nil, err
		}
		changes = append(changes, one(change)...)
	}
	return changes, nil
}

func (g grokBuild) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	changes, err := grokTUIOwn.remove(sys, g.tuiFile(sys))
	if err != nil {
		return nil, err
	}
	// A desktop file without AgentBell's command holds none of its entries: it is left alone,
	// even when it can't be read.
	b, err := sys.File(g.desktopFile(sys))
	if err != nil || !bytes.Contains(b, []byte("--agent "+grokBuildID)) {
		return changes, err
	}
	change, err := grokDesktop.remove(sys, g.desktopFile(sys))
	if err != nil {
		return nil, err
	}
	return append(changes, one(change)...), nil
}

// Check is the state of each part that is on this machine or holds AgentBell's Hooks.
func (g grokBuild) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	parts := []setup.HookStatus{}
	if tui := grokTUIOwn.check(sys, g.tuiFile(sys), g.tuiContent(cmd)); g.tui(sys) || tui.State != setup.HookAbsent {
		parts = append(parts, tui)
	}
	if desktop := grokDesktop.check(sys, g.desktopFile(sys), cmd); g.desktop(sys) || desktop.State != setup.HookAbsent {
		parts = append(parts, withError(desktop))
	}
	st := setup.HookStatus{Events: map[alert.Event]setup.HookState{}}
	if len(parts) == 0 {
		st.Files = []string{g.tuiFile(sys), g.desktopFile(sys)}
		for _, l := range grokHooks {
			st.Events[l.event] = setup.HookAbsent
		}
		st.State = setup.HookAbsent
		return st
	}
	each := map[alert.Event][]setup.HookState{}
	for _, part := range parts {
		st.Files = append(st.Files, part.Files...)
		if part.State == setup.HookBlocked {
			st.State, st.Problem, st.Events = setup.HookBlocked, part.Problem, map[alert.Event]setup.HookState{}
			return st
		}
		for e, state := range part.Events {
			each[e] = append(each[e], state)
		}
	}
	for e, states := range each {
		st.Events[e] = combine(states)
	}
	st.State = overall(st.Events)
	return st
}

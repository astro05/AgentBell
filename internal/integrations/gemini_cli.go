// SPDX-License-Identifier: MIT

package integrations

import (
	"context"
	"path/filepath"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// geminiCLI is Gemini CLI. Checked against Gemini CLI 0.73.0, its hooks reference and its source on
// 2026-12-09: user hooks live in settings.json (comments allowed) under hooks.<Event> as groups;
// "timeout" is in milliseconds; the notification type is ToolPermission, the only one; there is no
// event for an error; commands run through PowerShell on Windows and bash elsewhere; user hooks
// need no trust; hooksConfig.enabled = false turns every hook off (Q7).
type geminiCLI struct{}

const geminiCLIID = "gemini-cli"

func (geminiCLI) AgentID() string     { return geminiCLIID }
func (geminiCLI) AgentName() string   { return "Gemini CLI" }
func (geminiCLI) Tier() setup.Tier    { return setup.TierMust }
func (geminiCLI) Unsupported() string { return "" }

// Host is never true: Gemini CLI sets nothing in a Hook's environment that only it would.
func (geminiCLI) Host(func(string) string) (isHost bool, session string) { return false, "" }

func (geminiCLI) Overlaps(context.Context, setup.System) []string { return nil }

func (geminiCLI) Map(in alert.HookInput) (alert.Mapped, bool) {
	return withFolder(sharedMap(in), in, "GEMINI_PROJECT_DIR"), true
}

// home is the folder Gemini CLI takes for the home folder: GEMINI_CLI_HOME replaces it.
func (geminiCLI) home(sys setup.System) string {
	if dir := sys.Getenv("GEMINI_CLI_HOME"); dir != "" {
		return dir
	}
	return sys.Home
}

func (g geminiCLI) file(sys setup.System) string {
	return filepath.Join(g.home(sys), ".gemini", "settings.json")
}

// Detect finds gemini on PATH, its folder under GEMINI_CLI_HOME, or its settings file: ~/.gemini
// alone may be Antigravity CLI's.
func (g geminiCLI) Detect(ctx context.Context, sys setup.System) setup.Detection {
	if found := detectDir(ctx, sys, "gemini", []string{"gemini", "--version"}); found.Installed {
		return found
	}
	if sys.Getenv("GEMINI_CLI_HOME") != "" {
		return detectDir(ctx, sys, "", nil, filepath.Join(g.home(sys), ".gemini"))
	}
	if _, err := sys.Stat(g.file(sys)); err == nil {
		return setup.Detection{Installed: true, Evidence: g.file(sys) + " exists"}
	}
	return setup.Detection{}
}

// geminiTimeout is how long Gemini CLI lets the Hook run, in milliseconds.
const geminiTimeout = 10000

var geminiGroups = hookGroups{
	id:     geminiCLIID,
	format: edit.FormatJSONC,
	lists: []hookList{
		{alert.EventDone, "AfterAgent", "", false},
		{alert.EventWaiting, "Notification", "ToolPermission", false},
		// The start hooks (SPEC-Integrations-001 D16): the prompt, and every tool call, no matcher.
		{alert.EventRunning, "BeforeAgent", "", false},
		{alert.EventRunning, "BeforeTool", "", false},
	},
	entry: func(cmd setup.HookCommand, l hookList) []byte {
		return compact(hookGroup{Matcher: l.matcher, Hooks: []groupHook{{Type: "command", Command: cmd.Line(geminiCLIID, l.event), Timeout: geminiTimeout}}})
	},
}

func (g geminiCLI) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	change, err := geminiGroups.install(sys, g.file(sys), cmd)
	return one(change), err
}

func (g geminiCLI) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	change, err := geminiGroups.remove(sys, g.file(sys))
	return one(change), err
}

const geminiHooksOffNote = "Gemini CLI runs no hooks while hooksConfig.enabled is false"

func (g geminiCLI) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	st := geminiGroups.check(sys, g.file(sys), cmd)
	if st.State != setup.HookBlocked && isFalse(setting(settings(sys, g.file(sys)), "hooksConfig", "enabled")) {
		st.Notes = append(st.Notes, geminiHooksOffNote)
	}
	return st
}

// OwnNotifications reads general.enableNotifications, which is off unless true.
func (g geminiCLI) OwnNotifications(_ context.Context, sys setup.System) []string {
	if isTrue(setting(settings(sys, g.file(sys)), "general", "enableNotifications")) {
		return []string{"Gemini CLI general.enableNotifications"}
	}
	return nil
}

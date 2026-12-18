// SPDX-License-Identifier: MIT

package integrations

import (
	"context"
	"encoding/json"
	"path/filepath"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// auggie is Augment Auggie. Checked against Auggie 1.2.3 and its hooks documentation on
// 2026-12-09: user hooks live in ~/.augment/settings.json as groups under hooks.<Event>; a hook
// with "args" runs "command" as a program with those arguments, without a shell; "timeout" is in
// milliseconds; Stop says why the turn ended (agent_stop_cause: end_turn, interrupted,
// empty_completion, error); Notification is any notification Auggie shows (notification_type info,
// warning or error, notification_message); the session is conversation_id (Q10).
type auggie struct{}

const auggieID = "auggie"

func (auggie) AgentID() string     { return auggieID }
func (auggie) AgentName() string   { return "Augment Auggie" }
func (auggie) Tier() setup.Tier    { return setup.TierShould }
func (auggie) Unsupported() string { return "" }

// Host is never true: Auggie sets nothing in a Hook's environment that only it would.
func (auggie) Host(func(string) string) (isHost bool, session string) { return false, "" }

func (auggie) Overlaps(context.Context, setup.System) []string         { return nil }
func (auggie) OwnNotifications(context.Context, setup.System) []string { return nil }

// Map: the Stop Hook names no Event, and its payload says error or not; a turn the user
// interrupted gives no Alert; a notification of type error is an error, any other one waits for
// the user, with its text (Q10).
func (auggie) Map(in alert.HookInput) (alert.Mapped, bool) {
	out := withFolder(sharedMap(in), in, "AUGMENT_PROJECT_DIR")
	var p struct {
		StopCause string `json:"agent_stop_cause"`
		Type      string `json:"notification_type"`
		Message   string `json:"notification_message"`
	}
	if json.Unmarshal(in.Payload, &p) != nil {
		return out, true
	}
	switch {
	case in.Event == "" && p.StopCause == "interrupted":
		return alert.Mapped{}, false
	case in.Event == "" && p.StopCause == "error":
		out.Event = alert.EventError
	case in.Event == alert.EventWaiting && p.Type == "error":
		out.Event, out.Message = alert.EventError, ""
	case in.Event == alert.EventWaiting && out.Message == "":
		out.Message = p.Message
	}
	return out, true
}

func (auggie) dir(sys setup.System) string { return filepath.Join(sys.Home, ".augment") }

func (a auggie) file(sys setup.System) string { return filepath.Join(a.dir(sys), "settings.json") }

func (a auggie) Detect(ctx context.Context, sys setup.System) setup.Detection {
	return detectDir(ctx, sys, "auggie", []string{"auggie", "--version"}, a.dir(sys))
}

// auggieTimeout is how long Auggie lets the Hook run, in milliseconds.
const auggieTimeout = 10000

var auggieGroups = hookGroups{
	id:     auggieID,
	format: edit.FormatJSONC,
	lists: []hookList{
		{alert.EventDone, "Stop", "", true},
		{alert.EventWaiting, "Notification", "", false},
		// The start hooks (SPEC-Integrations-001 D16): the prompt, and every tool call, no matcher.
		{alert.EventRunning, "PromptSubmit", "", false},
		{alert.EventRunning, "PreToolUse", "", false},
	},
	entry: func(cmd setup.HookCommand, l hookList) []byte {
		argv := cmd.Argv(auggieID, l.arg())
		return compact(hookGroup{Hooks: []groupHook{{Type: "command", Command: argv[0], Args: argv[1:], Timeout: auggieTimeout}}})
	},
}

func (a auggie) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	change, err := auggieGroups.install(sys, a.file(sys), cmd)
	return one(change), err
}

func (a auggie) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	change, err := auggieGroups.remove(sys, a.file(sys))
	return one(change), err
}

func (a auggie) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	return withError(auggieGroups.check(sys, a.file(sys), cmd))
}

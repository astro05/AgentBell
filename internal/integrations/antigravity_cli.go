// SPDX-License-Identifier: MIT

package integrations

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// antigravityCLI is Antigravity CLI (agy). Checked against Antigravity CLI 1.5.27, its hooks
// documentation and its changelog on 2026-12-09: ~/.gemini/config/hooks.json maps hook names to
// their events, each a list of handlers; Stop is the only event for the end of a turn, and there
// is none for a question; "timeout" is in seconds; commands go to cmd.exe on Windows as written;
// terminationReason is upper case (Q7).
type antigravityCLI struct{}

const antigravityCLIID = "antigravity-cli"

func (antigravityCLI) AgentID() string     { return antigravityCLIID }
func (antigravityCLI) AgentName() string   { return "Antigravity CLI" }
func (antigravityCLI) Tier() setup.Tier    { return setup.TierMust }
func (antigravityCLI) Unsupported() string { return "" }

// Host is never true: Antigravity CLI sets nothing in a Hook's environment that only it would.
func (antigravityCLI) Host(func(string) string) (isHost bool, session string) { return false, "" }

func (antigravityCLI) Overlaps(context.Context, setup.System) []string         { return nil }
func (antigravityCLI) OwnNotifications(context.Context, setup.System) []string { return nil }

// Map decides from the Stop payload: error when it carries an error or ends in ERROR; nothing
// when the user cancelled the turn, being there (Q7); done otherwise. The start hooks are running.
func (antigravityCLI) Map(in alert.HookInput) (alert.Mapped, bool) {
	out := sharedMap(in)
	if in.Event == alert.EventRunning {
		return out, true // a start hook (D16): nothing in its payload decides
	}
	var stop struct {
		Error             any    `json:"error"`
		TerminationReason string `json:"terminationReason"`
	}
	if json.Unmarshal(in.Payload, &stop) == nil {
		message, _ := stop.Error.(string)
		switch {
		case strings.EqualFold(stop.TerminationReason, "USER_CANCELED"):
			return alert.Mapped{}, false
		case message != "" || strings.EqualFold(stop.TerminationReason, "ERROR"):
			out.Event = alert.EventError
		}
	}
	return out, true
}

func (antigravityCLI) dir(sys setup.System) string {
	return filepath.Join(sys.Home, ".gemini", "config")
}

func (a antigravityCLI) file(sys setup.System) string { return filepath.Join(a.dir(sys), "hooks.json") }

func (a antigravityCLI) Detect(ctx context.Context, sys setup.System) setup.Detection {
	return detectDir(ctx, sys, "agy", []string{"agy", "--version"}, a.dir(sys))
}

// antigravityTimeout is how long Antigravity CLI lets the Hook run, in seconds.
const antigravityTimeout = 10

// antigravityHooks is AgentBell's hook in the file: its own name, agentbell, with one handler for
// Stop that names no Event.
var antigravityHooks = hookGroups{
	id:   antigravityCLIID,
	key:  "agentbell",
	flat: true,
	lists: []hookList{
		{alert.EventDone, "Stop", "", true},
		// The start hooks (SPEC-Integrations-001 D16): the prompt, and every tool call, no matcher.
		{alert.EventRunning, "PreInvocation", "", false},
		{alert.EventRunning, "PreToolUse", "", false},
	},
	entry: func(cmd setup.HookCommand, l hookList) []byte {
		return compact(groupHook{Type: "command", Command: cmd.Line(antigravityCLIID, l.arg()), Timeout: antigravityTimeout})
	},
}

func (a antigravityCLI) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	change, err := antigravityHooks.install(sys, a.file(sys), cmd)
	return one(change), err
}

func (a antigravityCLI) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	change, err := antigravityHooks.remove(sys, a.file(sys))
	return one(change), err
}

const antigravityRestartNote = "Restart Antigravity CLI to load the hook"

func (a antigravityCLI) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	st := withError(antigravityHooks.check(sys, a.file(sys), cmd))
	if st.State != setup.HookAbsent && st.State != setup.HookBlocked {
		st.Notes = append(st.Notes, antigravityRestartNote)
	}
	return st
}

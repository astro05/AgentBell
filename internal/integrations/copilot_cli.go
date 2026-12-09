// SPDX-License-Identifier: MIT

package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// copilotCLI is GitHub Copilot CLI. Checked against Copilot CLI 1.0.123 and its hooks reference on
// 2026-12-09: every *.json file in $COPILOT_HOME/hooks is read when the CLI starts, so AgentBell
// has a file of its own there; "exec" with "args" runs a program without a shell; the
// notification hook takes a matcher on notification_type (Q2).
type copilotCLI struct{}

const copilotCLIID = "copilot-cli"

func (copilotCLI) AgentID() string     { return copilotCLIID }
func (copilotCLI) AgentName() string   { return "GitHub Copilot CLI" }
func (copilotCLI) Tier() setup.Tier    { return setup.TierMust }
func (copilotCLI) Unsupported() string { return "" }

// Host is never true: Copilot CLI sets nothing in a Hook's environment that only it would.
func (copilotCLI) Host(func(string) string) (isHost bool, session string) { return false, "" }

func (copilotCLI) Overlaps(context.Context, setup.System) []string         { return nil }
func (copilotCLI) OwnNotifications(context.Context, setup.System) []string { return nil }

// The notification types that mean Copilot waits for the user: its matcher, and Map's guard.
var copilotWaiting = []string{"permission_prompt", "elicitation_dialog"}

// Map is the shared one, except that a notification of another type is no Alert: the matcher
// already keeps those away, this is a second guard (Q2).
func (copilotCLI) Map(in alert.HookInput) (alert.Mapped, bool) {
	out := sharedMap(in)
	if out.Event == alert.EventWaiting {
		kind := ReadPayload(in.Payload).NotificationType
		if kind != "" && !slices.Contains(copilotWaiting, kind) {
			return alert.Mapped{}, false
		}
	}
	return out, true
}

// dir is Copilot CLI's home folder.
func (copilotCLI) dir(sys setup.System) string {
	if dir := sys.Getenv("COPILOT_HOME"); dir != "" {
		return dir
	}
	return filepath.Join(sys.Home, ".copilot")
}

// file is AgentBell's own hook file.
func (c copilotCLI) file(sys setup.System) string {
	return filepath.Join(c.dir(sys), "hooks", "agentbell.json")
}

func (c copilotCLI) Detect(ctx context.Context, sys setup.System) setup.Detection {
	if _, err := sys.LookPath("copilot"); err == nil {
		return setup.Detection{Installed: true, Evidence: "copilot on PATH", Version: sys.Version(ctx, []string{"copilot", "--version"})}
	}
	if info, err := sys.Stat(c.dir(sys)); err == nil && info.IsDir() {
		return setup.Detection{Installed: true, Evidence: c.dir(sys) + " exists"}
	}
	return setup.Detection{}
}

// The hooks of AgentBell's file: Copilot's event, the Event, and the matcher.
var copilotHooks = []struct {
	name    string
	event   alert.Event
	matcher string
}{
	{"agentStop", alert.EventDone, ""},
	{"notification", alert.EventWaiting, strings.Join(copilotWaiting, "|")},
	{"errorOccurred", alert.EventError, ""},
}

type copilotHook struct {
	Type    string   `json:"type"`
	Matcher string   `json:"matcher,omitempty"`
	Exec    string   `json:"exec"`
	Args    []string `json:"args"`
}

type copilotFile struct {
	Version int `json:"version"`
	Hooks   struct {
		AgentStop     []copilotHook `json:"agentStop"`
		Notification  []copilotHook `json:"notification"`
		ErrorOccurred []copilotHook `json:"errorOccurred"`
	} `json:"hooks"`
}

// content is AgentBell's file for cmd.
func (copilotCLI) content(cmd setup.HookCommand) []byte {
	var f copilotFile
	f.Version = 1
	lists := []*[]copilotHook{&f.Hooks.AgentStop, &f.Hooks.Notification, &f.Hooks.ErrorOccurred}
	for i, h := range copilotHooks {
		argv := cmd.Argv(copilotCLIID, h.event)
		*lists[i] = []copilotHook{{Type: "command", Matcher: h.matcher, Exec: argv[0], Args: argv[1:]}}
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(f) // strings and a number: it can't fail
	return out.Bytes()
}

func (c copilotCLI) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	path := c.file(sys)
	before, err := sys.File(path)
	if err != nil {
		return nil, err
	}
	want := c.content(cmd)
	if bytes.Equal(before, want) {
		return nil, nil
	}
	verb := "add"
	if before != nil {
		verb = "update"
	}
	change := edit.Change{Path: path, Format: edit.FormatOwn, Before: before, After: want, Mode: 0o644}
	for _, h := range copilotHooks {
		change.Summary = append(change.Summary, verb+" "+h.name+" hook: "+strings.Join(alert.NotifyArgs(copilotCLIID, h.event), " "))
	}
	return []edit.Change{change}, nil
}

func (c copilotCLI) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	path := c.file(sys)
	before, err := sys.File(path)
	if err != nil || before == nil {
		return nil, err
	}
	// The file is AgentBell's as a whole (SPEC-Setup-001 D7 c): it goes.
	change := edit.Change{Path: path, Format: edit.FormatOwn, Before: before}
	for _, h := range copilotHooks {
		change.Summary = append(change.Summary, "remove "+h.name+" hook")
	}
	return []edit.Change{change}, nil
}

const copilotRestartNote = "Restart Copilot CLI to load the hook"

func (c copilotCLI) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	path := c.file(sys)
	st := setup.HookStatus{Files: []string{path}, Events: map[alert.Event]setup.HookState{}}
	before, err := sys.File(path)
	if err != nil {
		st.State, st.Problem = setup.HookBlocked, edit.CodeParse
		return st
	}
	state := setup.HookAbsent
	switch {
	case before == nil:
	case bytes.Equal(before, c.content(cmd)):
		state = setup.HookInstalled
	default:
		state = setup.HookOutdated
		var f copilotFile
		if json.Unmarshal(before, &f) == nil && len(f.Hooks.AgentStop) > 0 && f.Hooks.AgentStop[0].Exec != "" {
			if _, err := sys.Stat(f.Hooks.AgentStop[0].Exec); err != nil {
				state = setup.HookStale // the program the Hooks run is gone
			}
		}
	}
	for _, h := range copilotHooks {
		st.Events[h.event] = state
	}
	st.State = state
	if state != setup.HookAbsent {
		// Copilot reads its hook files when it starts (1.0.123).
		st.Notes = []string{copilotRestartNote}
	}
	return st
}

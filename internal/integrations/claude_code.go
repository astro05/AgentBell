// SPDX-License-Identifier: MIT

package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// claudeCode is Claude Code. Checked against Claude Code 2.1.311 and its hooks and settings
// documentation on 2026-12-09: a command hook may name a program and its arguments ("command" with "args"), which
// Claude Code runs without a shell; "async" and "timeout" (seconds) are per hook; a matcher lists
// the notification types, separated by |; settings are read again when the file changes.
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
	p := ReadPayload(in.Payload)
	out := alert.Mapped{Event: in.Event, Session: p.Session}
	if out.Event == "" {
		out.Event = alert.EventDone
	}
	if out.Event == alert.EventWaiting {
		out.Message = p.Message
	}
	return out, true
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

// The lists of Claude Code's settings that the Hooks go into, one per Event.
var claudeCodeLists = []struct {
	event   alert.Event
	name    string // Claude Code's name of the hook event
	matcher string
}{
	{alert.EventDone, "Stop", ""},
	// idle_prompt is left out: it repeats the end of the turn a minute later.
	{alert.EventWaiting, "Notification", "permission_prompt|elicitation_dialog|agent_needs_input"},
	{alert.EventError, "StopFailure", ""},
}

// claudeCodeGroup is one entry of such a list, as far as AgentBell reads and writes it.
type claudeCodeGroup struct {
	Matcher string           `json:"matcher,omitempty"`
	Hooks   []claudeCodeHook `json:"hooks"`
}

type claudeCodeHook struct {
	Type    string   `json:"type"`
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	Async   bool     `json:"async,omitempty"`
	Timeout int      `json:"timeout,omitempty"`
}

// How long Claude Code lets the Hook run, in seconds. AgentBell is back within a second; this
// only bounds a call that hangs.
const claudeCodeTimeout = 10

// entry is AgentBell's entry for one list.
func (claudeCode) entry(cmd setup.HookCommand, e alert.Event, matcher string) []byte {
	argv := cmd.Argv(claudeCodeID, e)
	group := claudeCodeGroup{Matcher: matcher, Hooks: []claudeCodeHook{{
		Type: "command", Command: argv[0], Args: argv[1:], Async: true, Timeout: claudeCodeTimeout,
	}}}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(group) // strings, a bool and a number: it can't fail
	return bytes.TrimSuffix(out.Bytes(), []byte("\n"))
}

// isOurs is the Marker: an entry whose every hook calls `agentbell notify --agent claude-code`,
// with its arguments apart or, as a user may have written it, in one line.
func (claudeCode) isOurs(elem []byte) bool {
	var group claudeCodeGroup
	if json.Unmarshal(elem, &group) != nil || len(group.Hooks) == 0 {
		return false
	}
	for _, hook := range group.Hooks {
		argv := append([]string{hook.Command}, hook.Args...)
		if !edit.IsHookArgv(argv, claudeCodeID) && !edit.IsHookLine(hook.Command, claudeCodeID) {
			return false
		}
	}
	return true
}

// ours returns AgentBell's entries in one list.
func (c claudeCode) ours(doc *edit.JSONDoc, pointer string) (ours [][]byte) {
	for _, elem := range doc.Elements(pointer) {
		if c.isOurs(elem) {
			ours = append(ours, elem)
		}
	}
	return ours
}

func (c claudeCode) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	path := c.file(sys)
	before, doc, backup, err := c.open(sys, path)
	if err != nil {
		return nil, err
	}
	change := edit.Change{Path: path, Format: edit.FormatJSON, Before: before, Mode: 0o644}
	for _, list := range claudeCodeLists {
		pointer, want, verb := "/hooks/"+list.name, c.entry(cmd, list.event, list.matcher), "add"
		ours := c.ours(doc, pointer)
		if len(ours) == 1 && bytes.Equal(ours[0], want) {
			continue
		}
		if len(ours) > 0 {
			verb = "update"
			if _, err := doc.RemoveWhere(pointer, c.isOurs, backup); err != nil {
				return nil, edit.At(path, err)
			}
		}
		if err := doc.Append(pointer, want); err != nil {
			return nil, edit.At(path, err)
		}
		change.Summary = append(change.Summary, verb+" "+list.name+" hook: "+strings.Join(alert.NotifyArgs(claudeCodeID, list.event), " "))
	}
	if change.Summary == nil {
		return nil, nil
	}
	change.After = doc.Bytes()
	return []edit.Change{change}, nil
}

func (c claudeCode) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	path := c.file(sys)
	before, doc, backup, err := c.open(sys, path)
	if err != nil || before == nil {
		return nil, err
	}
	change := edit.Change{Path: path, Format: edit.FormatJSON, Before: before, Mode: 0o644}
	for _, list := range claudeCodeLists {
		n, err := doc.RemoveWhere("/hooks/"+list.name, c.isOurs, backup)
		if err != nil {
			return nil, edit.At(path, err)
		}
		if n > 0 {
			change.Summary = append(change.Summary, "remove "+list.name+" hook")
		}
	}
	if change.Summary == nil {
		return nil, nil
	}
	change.After = doc.Bytes()
	return []edit.Change{change}, nil
}

// open reads the settings file and its backup. before is nil when there is no file.
func (claudeCode) open(sys setup.System, path string) (before []byte, doc *edit.JSONDoc, backup []byte, err error) {
	if before, err = sys.File(path); err != nil {
		return nil, nil, nil, err
	}
	if backup, err = sys.File(path + edit.BackupSuffix); err != nil {
		return nil, nil, nil, err
	}
	if doc, err = edit.OpenJSON(before, edit.FormatJSON); err != nil {
		return nil, nil, nil, edit.At(path, err)
	}
	return before, doc, backup, nil
}

func (c claudeCode) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	path := c.file(sys)
	st := setup.HookStatus{Files: []string{path}, Events: map[alert.Event]setup.HookState{}}
	_, doc, _, err := c.open(sys, path)
	if err != nil {
		st.State, st.Problem = setup.HookBlocked, edit.CodeParse
		return st
	}
	states := map[setup.HookState]int{}
	for _, list := range claudeCodeLists {
		state := c.state(sys, c.ours(doc, "/hooks/"+list.name), c.entry(cmd, list.event, list.matcher))
		st.Events[list.event] = state
		states[state]++
	}
	switch {
	case states[setup.HookAbsent] == len(claudeCodeLists):
		st.State = setup.HookAbsent
	case states[setup.HookStale] > 0:
		st.State = setup.HookStale
	case states[setup.HookOutdated] > 0:
		st.State = setup.HookOutdated
	case states[setup.HookAbsent] > 0:
		st.State = setup.HookPartial
	default:
		st.State = setup.HookInstalled
	}
	return st
}

// state is the state of one list's Hook: ours are AgentBell's entries in it, want the one it
// should have.
func (claudeCode) state(sys setup.System, ours [][]byte, want []byte) setup.HookState {
	switch {
	case len(ours) == 0:
		return setup.HookAbsent
	case len(ours) == 1 && bytes.Equal(ours[0], want):
		return setup.HookInstalled
	}
	var group claudeCodeGroup
	if json.Unmarshal(ours[0], &group) == nil && len(group.Hooks) > 0 && len(group.Hooks[0].Args) > 0 {
		if _, err := sys.Stat(group.Hooks[0].Command); err != nil {
			return setup.HookStale // the program this Hook runs is gone
		}
	}
	return setup.HookOutdated
}

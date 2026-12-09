// SPDX-License-Identifier: MIT

package integrations

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// hookGroups is a JSON settings file whose hooks are lists of groups, one list per Agent event
// under "hooks", each group a list of hooks (Claude Code, Codex). AgentBell appends a group of its
// own to each list.
type hookGroups struct {
	id    string // the Agent's ID
	lists []hookList
	// entry is AgentBell's group for one list, as compact JSON.
	entry func(cmd setup.HookCommand, l hookList) []byte
}

// hookList is one list of such a file.
type hookList struct {
	event   alert.Event
	name    string // the Agent's name of the hook event: its key under "hooks"
	matcher string
}

// hookGroup is one entry of a list, as far as AgentBell reads and writes it.
type hookGroup struct {
	Matcher string      `json:"matcher,omitempty"`
	Hooks   []groupHook `json:"hooks"`
}

type groupHook struct {
	Type    string   `json:"type"`
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	Async   bool     `json:"async,omitempty"`
	Timeout int      `json:"timeout,omitempty"`
}

// compact is v as compact JSON, without HTML escapes.
func compact(v any) []byte {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v) // strings, bools and numbers: it can't fail
	return bytes.TrimSuffix(out.Bytes(), []byte("\n"))
}

// isOurs is the Marker: a group whose every hook calls `agentbell notify --agent <id>`, with its
// arguments apart or, as a user may have written it, in one line.
func (g hookGroups) isOurs(elem []byte) bool {
	var group hookGroup
	if json.Unmarshal(elem, &group) != nil || len(group.Hooks) == 0 {
		return false
	}
	for _, hook := range group.Hooks {
		argv := append([]string{hook.Command}, hook.Args...)
		if !edit.IsHookArgv(argv, g.id) && !edit.IsHookLine(hook.Command, g.id) {
			return false
		}
	}
	return true
}

// ours returns AgentBell's groups in the list at pointer, and the place of the first of them in
// the list; -1 when there is none.
func (g hookGroups) ours(doc *edit.JSONDoc, pointer string) (ours [][]byte, first int) {
	first = -1
	for i, elem := range doc.Elements(pointer) {
		if g.isOurs(elem) {
			if first < 0 {
				first = i
			}
			ours = append(ours, elem)
		}
	}
	return ours, first
}

// open reads the file at path and its backup. before is nil when there is no file.
func (hookGroups) open(sys setup.System, path string) (before []byte, doc *edit.JSONDoc, backup []byte, err error) {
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

// install is the change that makes the file at path hold AgentBell's groups for cmd; nil when it
// does.
func (g hookGroups) install(sys setup.System, path string, cmd setup.HookCommand) (*edit.Change, error) {
	before, doc, backup, err := g.open(sys, path)
	if err != nil {
		return nil, err
	}
	change := edit.Change{Path: path, Format: edit.FormatJSON, Before: before, Mode: 0o644}
	for _, list := range g.lists {
		pointer, want, verb := "/hooks/"+list.name, g.entry(cmd, list), "add"
		ours, _ := g.ours(doc, pointer)
		if len(ours) == 1 && bytes.Equal(ours[0], want) {
			continue
		}
		if len(ours) > 0 {
			verb = "update"
			if _, err := doc.RemoveWhere(pointer, g.isOurs, backup); err != nil {
				return nil, edit.At(path, err)
			}
		}
		if err := doc.Append(pointer, want); err != nil {
			return nil, edit.At(path, err)
		}
		change.Summary = append(change.Summary, verb+" "+list.name+" hook: "+strings.Join(alert.NotifyArgs(g.id, list.event), " "))
	}
	if change.Summary == nil {
		return nil, nil
	}
	change.After = doc.Bytes()
	return &change, nil
}

// remove is the change that takes AgentBell's groups out of the file at path; nil when it holds
// none.
func (g hookGroups) remove(sys setup.System, path string) (*edit.Change, error) {
	before, doc, backup, err := g.open(sys, path)
	if err != nil || before == nil {
		return nil, err
	}
	change := edit.Change{Path: path, Format: edit.FormatJSON, Before: before, Mode: 0o644}
	for _, list := range g.lists {
		n, err := doc.RemoveWhere("/hooks/"+list.name, g.isOurs, backup)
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
	return &change, nil
}

// states is the state of AgentBell's group in each list of doc, by Event.
func (g hookGroups) states(sys setup.System, doc *edit.JSONDoc, cmd setup.HookCommand) map[alert.Event]setup.HookState {
	states := map[alert.Event]setup.HookState{}
	for _, list := range g.lists {
		ours, _ := g.ours(doc, "/hooks/"+list.name)
		states[list.event] = groupState(sys, ours, g.entry(cmd, list))
	}
	return states
}

// groupState is the state of one list's Hook: ours are AgentBell's groups in it, want the one it
// should have.
func groupState(sys setup.System, ours [][]byte, want []byte) setup.HookState {
	switch {
	case len(ours) == 0:
		return setup.HookAbsent
	case len(ours) == 1 && bytes.Equal(ours[0], want):
		return setup.HookInstalled
	}
	var group hookGroup
	if json.Unmarshal(ours[0], &group) == nil && len(group.Hooks) > 0 && len(group.Hooks[0].Args) > 0 {
		if _, err := sys.Stat(group.Hooks[0].Command); err != nil {
			return setup.HookStale // the program this Hook runs is gone
		}
	}
	return setup.HookOutdated
}

// overall is the state of an Agent's Hooks from the states of its Events.
func overall(states map[alert.Event]setup.HookState) setup.HookState {
	count := map[setup.HookState]int{}
	for _, state := range states {
		count[state]++
	}
	switch {
	case count[setup.HookAbsent] == len(states):
		return setup.HookAbsent
	case count[setup.HookStale] > 0:
		return setup.HookStale
	case count[setup.HookOutdated] > 0:
		return setup.HookOutdated
	case count[setup.HookAbsent] > 0:
		return setup.HookPartial
	}
	return setup.HookInstalled
}

// sharedMap is Map for an Agent whose Hooks name their Event: the session from the payload and,
// when the Agent waits for the user, what it asks (D1, D2).
func sharedMap(in alert.HookInput) alert.Mapped {
	p := ReadPayload(in.Payload)
	out := alert.Mapped{Event: in.Event, Session: p.Session}
	if out.Event == "" {
		out.Event = alert.EventDone
	}
	if out.Event == alert.EventWaiting {
		out.Message = p.Message
	}
	return out
}

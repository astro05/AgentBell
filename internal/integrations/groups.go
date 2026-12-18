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

// hookGroups is a JSON settings file whose hooks are lists, one list per Agent event under one
// key ("hooks"): lists of groups, each group a list of hooks (Claude Code, Codex, Gemini CLI, Qwen
// Code, Auggie, Devin), or lists of hooks themselves (Antigravity CLI). AgentBell appends an entry
// of its own to each list.
type hookGroups struct {
	id     string // the Agent's ID
	format edit.Format
	key    string // the key the lists are under; "" for "hooks"
	flat   bool   // the lists hold hooks, not groups
	lists  []hookList
	// entry is AgentBell's entry for one list, as compact JSON.
	entry func(cmd setup.HookCommand, l hookList) []byte
	// seed is what a file AgentBell makes holds besides its entries (Grok Build desktop's
	// "version"); a file left with only that when they go is deleted, unless it was there before.
	seed []byte
}

// pointer is the place of one list in the file.
func (g hookGroups) pointer(l hookList) string {
	key := g.key
	if key == "" {
		key = "hooks"
	}
	return "/" + key + "/" + l.name
}

// fileFormat is the format the file is read and written in.
func (g hookGroups) fileFormat() edit.Format {
	if g.format == "" {
		return edit.FormatJSON
	}
	return g.format
}

// hooksOf are the hooks of one entry of a list; nil when it isn't an entry AgentBell can read.
func (g hookGroups) hooksOf(elem []byte) []groupHook {
	if g.flat {
		var hook groupHook
		if json.Unmarshal(elem, &hook) != nil {
			return nil
		}
		return []groupHook{hook}
	}
	var group hookGroup
	if json.Unmarshal(elem, &group) != nil {
		return nil
	}
	return group.Hooks
}

// hookList is one list of such a file.
type hookList struct {
	event   alert.Event
	name    string // the Agent's name of the hook event: its key under "hooks"
	matcher string
	payload bool // the Hook names no Event: the payload decides between done and error (D1)
}

// arg is the Event the Hook names: none when the payload decides.
func (l hookList) arg() alert.Event {
	if l.payload {
		return ""
	}
	return l.event
}

// hookGroup is one entry of a list, as far as AgentBell reads and writes it.
type hookGroup struct {
	Matcher string      `json:"matcher,omitempty"`
	Hooks   []groupHook `json:"hooks"`
}

type groupHook struct {
	Type    string   `json:"type,omitempty"`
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
	hooks := g.hooksOf(elem)
	if len(hooks) == 0 {
		return false
	}
	for _, hook := range hooks {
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
func (g hookGroups) open(sys setup.System, path string) (before []byte, doc *edit.JSONDoc, backup []byte, err error) {
	if before, err = sys.File(path); err != nil {
		return nil, nil, nil, err
	}
	if backup, err = sys.File(path + edit.BackupSuffix); err != nil {
		return nil, nil, nil, err
	}
	start := before
	if len(bytes.TrimSpace(before)) == 0 && g.seed != nil {
		start = g.seed // no file, or an empty one
	}
	if doc, err = edit.OpenJSON(start, g.fileFormat()); err != nil {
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
	change := edit.Change{Path: path, Format: g.fileFormat(), Before: before, Mode: 0o644}
	for _, list := range g.lists {
		pointer, want, verb := g.pointer(list), g.entry(cmd, list), "add"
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
		change.Summary = append(change.Summary, verb+" "+list.name+" hook: "+strings.Join(alert.NotifyArgs(g.id, list.arg()), " "))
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
	change := edit.Change{Path: path, Format: g.fileFormat(), Before: before, Mode: 0o644}
	for _, list := range g.lists {
		n, err := doc.RemoveWhere(g.pointer(list), g.isOurs, backup)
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
	if g.seed != nil && sameJSON(change.After, g.seed) {
		switch {
		case backup == nil:
			change.After = nil // the file AgentBell made, with nothing of the user's
		case len(bytes.TrimSpace(backup)) == 0:
			change.After = backup // the empty file it was
		}
	}
	return &change, nil
}

// withError is st with its done Hook's state as the state of error too, for a Stop Hook whose
// payload decides between done and error (D1); the state of an error Hook of its own stands.
func withError(st setup.HookStatus) setup.HookStatus {
	if state, ok := st.Events[alert.EventDone]; ok {
		if _, has := st.Events[alert.EventError]; !has {
			st.Events[alert.EventError] = state
		}
	}
	return st
}

// sameJSON reports whether a and b hold the same JSON value, whatever their spacing.
func sameJSON(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && bytes.Equal(compact(x), compact(y))
}

// check is the state of AgentBell's entries in the file at path: blocked when it can't be read.
func (g hookGroups) check(sys setup.System, path string, cmd setup.HookCommand) setup.HookStatus {
	st := setup.HookStatus{Files: []string{path}}
	_, doc, _, err := g.open(sys, path)
	if err != nil {
		st.State, st.Problem, st.Events = setup.HookBlocked, edit.CodeParse, map[alert.Event]setup.HookState{}
		return st
	}
	st.Events = g.states(sys, doc, cmd)
	st.State = overall(st.Events)
	return st
}

// states is the state of AgentBell's group in each list of doc, by Event. An Event with several
// lists (running: the prompt and the before-tool event, SPEC-Integrations-001 D16) has the state
// of them together.
func (g hookGroups) states(sys setup.System, doc *edit.JSONDoc, cmd setup.HookCommand) map[alert.Event]setup.HookState {
	byEvent := map[alert.Event][]setup.HookState{}
	for _, list := range g.lists {
		ours, _ := g.ours(doc, g.pointer(list))
		byEvent[list.event] = append(byEvent[list.event], g.state(sys, ours, g.entry(cmd, list)))
	}
	states := map[alert.Event]setup.HookState{}
	for e, list := range byEvent {
		states[e] = combine(list)
	}
	return states
}

// state is the state of one list's Hook: ours are AgentBell's entries in it, want the one it
// should have.
func (g hookGroups) state(sys setup.System, ours [][]byte, want []byte) setup.HookState {
	switch {
	case len(ours) == 0:
		return setup.HookAbsent
	case len(ours) == 1 && bytes.Equal(ours[0], want):
		return setup.HookInstalled
	}
	if hooks := g.hooksOf(ours[0]); len(hooks) > 0 && len(hooks[0].Args) > 0 && gone(sys, hooks[0].Command) {
		return setup.HookStale // the program this Hook runs is gone
	}
	return setup.HookOutdated
}

// overall is the state of an Agent's Hooks from the states of its Events.
func overall(states map[alert.Event]setup.HookState) setup.HookState {
	list := make([]setup.HookState, 0, len(states))
	for _, state := range states {
		list = append(list, state)
	}
	return combine(list)
}

// combine is one state made of several: of an Agent's Events, or of one Event in several files.
func combine(states []setup.HookState) setup.HookState {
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
	out := alert.Mapped{Event: in.Event, Session: p.Session, Folder: p.Folder}
	if out.Event == "" {
		out.Event = alert.EventDone
	}
	if out.Event == alert.EventWaiting {
		out.Message = p.Message
	}
	return out
}

// withFolder gives m the first non-empty of the Integration's own folder variables when the
// payload named no folder (D15, *Folder sources*).
func withFolder(m alert.Mapped, in alert.HookInput, vars ...string) alert.Mapped {
	if m.Folder != "" || in.Getenv == nil {
		return m
	}
	for _, name := range vars {
		if v := in.Getenv(name); v != "" {
			m.Folder = v
			break
		}
	}
	return m
}

// SPDX-License-Identifier: MIT

// Package setuptest is what tests of Setup and of Integrations share: the conformance suite
// every Integration must pass (Run), and fake Integrations, one for each format an Agent's file
// can have (SPEC-Setup-001 §3.1, G10). Only tests and the e2e test build use it.
package setuptest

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

// Fake is an Agent that doesn't exist, with Hooks in one file of one format. It is installed on
// a machine when the folder of its file is there.
type Fake struct {
	ID, Name string
	Format   edit.Format
	Argv     bool   // JSON formats: the Hook as a program and arguments; else as a shell line
	File     string // below the home folder, written with slashes

	Why         string        // why it can't have a Hook; "" when it can
	Only        []alert.Event // the Events it offers; nil: done, waiting and error
	VersionArgv []string      // its version command; nil: it has none
	Also        []string      // the Agents whose Hooks it also runs
	Own         []string      // its own notification settings that are on
	Trust       bool          // its Hook must be trusted before it runs
	Note        string        // what it says about its Hook, when it has one
	Conflict    string        // Install refuses with E_CONFLICT and this message
	Faulty      bool          // a mistake on purpose: removal leaves a trailing comma behind
}

var _ setup.Integration = (*Fake)(nil)

// AgentID is the Fake's ID.
func (f *Fake) AgentID() string { return f.ID }

// AgentName is the Fake's display name.
func (f *Fake) AgentName() string { return f.Name }

// Host says that no Fake ever runs a Hook.
func (f *Fake) Host(func(string) string) (bool, string) { return false, "" }

// Map takes the Hook's own Event, or done.
func (f *Fake) Map(in alert.HookInput) (alert.Mapped, bool) {
	if f.Why != "" {
		return alert.Mapped{}, false
	}
	if in.Event == "" {
		in.Event = alert.EventDone
	}
	return alert.Mapped{Event: in.Event}, true
}

// Tier is "unsupported" for a Fake that can't have a Hook, else "should".
func (f *Fake) Tier() setup.Tier {
	if f.Why != "" {
		return setup.TierUnsupported
	}
	return setup.TierShould
}

// Unsupported is why the Fake can't have a Hook.
func (f *Fake) Unsupported() string { return f.Why }

// Path is the Fake's file on sys.
func (f *Fake) Path(sys setup.System) string {
	return filepath.Join(sys.Home, filepath.FromSlash(f.File))
}

// Detect finds the Fake when the folder of its file is there.
func (f *Fake) Detect(ctx context.Context, sys setup.System) setup.Detection {
	dir := filepath.Dir(f.Path(sys))
	if _, err := sys.Stat(dir); err != nil {
		return setup.Detection{}
	}
	found := setup.Detection{Installed: true, Evidence: dir + " exists"}
	if f.VersionArgv != nil {
		found.Version = sys.Version(ctx, f.VersionArgv)
	}
	return found
}

// Overlaps lists the Agents whose Hooks the Fake also runs.
func (f *Fake) Overlaps(context.Context, setup.System) []string { return f.Also }

// OwnNotifications lists the Fake's own notification settings that are on.
func (f *Fake) OwnNotifications(context.Context, setup.System) []string { return f.Own }

func (f *Fake) events() []alert.Event {
	if f.Only != nil {
		return f.Only
	}
	return []alert.Event{alert.EventDone, alert.EventWaiting, alert.EventError}
}

// The Fake's name for each Event, as real Agents have theirs.
var eventKeys = map[alert.Event]string{
	alert.EventDone:    "Stop",
	alert.EventWaiting: "Notification",
	alert.EventError:   "StopFailure",
	alert.EventRunning: "UserPromptSubmit",
}

// entry is one Hook of a Fake in a JSON file.
type entry struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
}

func (f *Fake) entry(cmd setup.HookCommand, e alert.Event) []byte {
	var hook entry
	if f.Argv {
		argv := cmd.Argv(f.ID, e)
		hook = entry{Command: argv[0], Args: argv[1:]}
	} else {
		hook = entry{Command: cmd.Line(f.ID, e)}
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(hook) // strings only: it can't fail
	return bytes.TrimSuffix(out.Bytes(), []byte("\n"))
}

// isOurs is the Marker of the Fake's Hook among the entries of a JSON file, in either form.
func (f *Fake) isOurs(elem []byte) bool {
	var hook entry
	if json.Unmarshal(elem, &hook) != nil {
		return false
	}
	return edit.IsHookLine(hook.Command, f.ID) || edit.IsHookArgv(append([]string{hook.Command}, hook.Args...), f.ID)
}

// body is the Fake's AgentBell block.
func (f *Fake) body(cmd setup.HookCommand) string {
	var lines strings.Builder
	for _, e := range f.events() {
		switch f.Format {
		case edit.FormatTOML:
			lines.WriteString("[[hooks]]\nevent = \"" + eventKeys[e] + "\"\ncommand = \"" + cmd.Line(f.ID, e) + "\"\n")
		case edit.FormatYAML:
			lines.WriteString(strings.ToLower(eventKeys[e]) + "-command: " + cmd.Line(f.ID, e) + "\n")
		default:
			lines.WriteString(cmd.Line(f.ID, e) + "\n")
		}
	}
	return lines.String()
}

// The first line of a script the Fake makes.
const shebang = "#!/bin/sh\n"

// Install returns the change that gives the Fake's file its Hooks.
func (f *Fake) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	if f.Why != "" {
		return nil, nil
	}
	path := f.Path(sys)
	before, err := sys.File(path)
	if err != nil {
		return nil, err
	}
	if f.Conflict != "" {
		return nil, &edit.Error{Code: edit.CodeConflict, Path: path, Message: f.Conflict}
	}
	change := edit.Change{Path: path, Format: f.Format, Before: before, Mode: 0o644}
	switch f.Format {
	case edit.FormatJSON, edit.FormatJSONC:
		backup, err := sys.File(path + edit.BackupSuffix)
		if err != nil {
			return nil, err
		}
		doc, err := edit.OpenJSON(before, f.Format)
		if err != nil {
			return nil, edit.At(path, err)
		}
		for _, e := range f.events() {
			pointer, want, verb := "/hooks/"+eventKeys[e], f.entry(cmd, e), "add"
			ours := f.ours(doc, pointer)
			if len(ours) == 1 && bytes.Equal(ours[0], want) {
				continue
			}
			if len(ours) > 0 {
				verb = "update"
				if _, err := doc.RemoveWhere(pointer, f.isOurs, backup); err != nil {
					return nil, edit.At(path, err)
				}
			}
			if err := doc.Append(pointer, want); err != nil {
				return nil, edit.At(path, err)
			}
			change.Summary = append(change.Summary, verb+" "+eventKeys[e]+" hook: "+strings.Join(cmd.Argv(f.ID, e)[1:], " "))
		}
		change.After = doc.Bytes()
	case edit.FormatOwn:
		change.After = []byte("// agentbell: the hook of " + f.ID + "\n" + f.body(cmd))
		change.Summary = []string{"write the hook file"}
	default:
		start, pos, check := before, edit.BlockAtEnd, func([]byte) error { return nil }
		switch f.Format {
		case edit.FormatTOML:
			check = edit.CheckTOML
		case edit.FormatYAML:
			check = edit.CheckYAML
		case edit.FormatScript:
			pos, change.Mode = edit.BlockAfterFirstLine, 0o755
			if start == nil {
				start = []byte(shebang)
			}
		}
		if change.After, err = edit.SetBlock(start, f.body(cmd), pos, check); err != nil {
			return nil, edit.At(path, err)
		}
		change.Summary = []string{"add the hooks: agentbell notify --agent " + f.ID}
	}
	if before != nil && bytes.Equal(before, change.After) {
		return nil, nil
	}
	return []edit.Change{change}, nil
}

// ours returns the Fake's own entries in one list of a JSON file.
func (f *Fake) ours(doc *edit.JSONDoc, pointer string) (ours [][]byte) {
	for _, elem := range doc.Elements(pointer) {
		if f.isOurs(elem) {
			ours = append(ours, elem)
		}
	}
	return ours
}

// Remove returns the change that takes the Fake's Hooks out of its file.
func (f *Fake) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	if f.Why != "" {
		return nil, nil
	}
	path := f.Path(sys)
	before, err := sys.File(path)
	if err != nil || before == nil {
		return nil, err
	}
	backup, err := sys.File(path + edit.BackupSuffix)
	if err != nil {
		return nil, err
	}
	change := edit.Change{Path: path, Format: f.Format, Before: before, Mode: 0o644}
	switch f.Format {
	case edit.FormatJSON, edit.FormatJSONC:
		doc, err := edit.OpenJSON(before, f.Format)
		if err != nil {
			return nil, edit.At(path, err)
		}
		for _, e := range f.events() {
			n, err := doc.RemoveWhere("/hooks/"+eventKeys[e], f.isOurs, backup)
			if err != nil {
				return nil, edit.At(path, err)
			}
			if n > 0 {
				change.Summary = append(change.Summary, "remove "+eventKeys[e]+" hook")
			}
		}
		if change.Summary == nil {
			return nil, nil
		}
		change.After = doc.Bytes()
		if f.Faulty && change.After != nil {
			change.After = bytes.Replace(change.After, []byte("\n}"), []byte(",\n}"), 1)
		}
	case edit.FormatOwn:
		change.Summary = []string{"delete the hook file"}
	default:
		if _, has := edit.HasBlock(before); !has {
			return nil, nil
		}
		change.Summary = []string{"remove the hooks"}
		// A file the Fake made holds nothing else: for a script, its first line.
		if left := edit.RemoveBlock(before); backup != nil || (len(left) > 0 && string(left) != shebang) {
			change.After = left
		}
	}
	return []edit.Change{change}, nil
}

// Check reads the state of the Fake's Hooks from its file.
func (f *Fake) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	if f.Why != "" {
		return setup.HookStatus{State: setup.HookUnsupported}
	}
	path := f.Path(sys)
	st := setup.HookStatus{Files: []string{path}, Events: map[alert.Event]setup.HookState{}}
	blocked := func() setup.HookStatus {
		st.State, st.Problem = setup.HookBlocked, edit.CodeParse
		return st
	}
	now, err := sys.File(path)
	if err != nil {
		return blocked()
	}
	switch f.Format {
	case edit.FormatJSON, edit.FormatJSONC:
		doc, err := edit.OpenJSON(now, f.Format)
		if err != nil {
			return blocked()
		}
		for _, e := range f.events() {
			st.Events[e] = f.entryState(sys, f.ours(doc, "/hooks/"+eventKeys[e]), f.entry(cmd, e))
		}
	default:
		state := setup.HookAbsent
		want := f.body(cmd)
		if f.Format == edit.FormatOwn {
			want = "// agentbell: the hook of " + f.ID + "\n" + want
			if now != nil {
				state = setup.HookOutdated
			}
			if string(now) == want {
				state = setup.HookInstalled
			}
		} else if body, has := edit.HasBlock(now); has {
			state = setup.HookOutdated
			if body == want {
				state = setup.HookInstalled
			}
		}
		for _, e := range f.events() {
			st.Events[e] = state
		}
	}
	st.State = overall(st.Events)
	if st.State == setup.HookInstalled && f.Trust {
		st.State = setup.HookNeedsTrust
	}
	if st.State != setup.HookAbsent && f.Note != "" {
		st.Notes = []string{f.Note}
	}
	return st
}

// entryState is the state of one Event's Hook: ours are the Fake's entries for it, want is the
// one it should have.
func (f *Fake) entryState(sys setup.System, ours [][]byte, want []byte) setup.HookState {
	switch {
	case len(ours) == 0:
		return setup.HookAbsent
	case len(ours) == 1 && bytes.Equal(ours[0], want):
		return setup.HookInstalled
	}
	var hook entry
	if json.Unmarshal(ours[0], &hook) == nil && len(hook.Args) > 0 {
		if _, err := sys.Stat(hook.Command); err != nil {
			return setup.HookStale // the program this Hook runs is gone
		}
	}
	return setup.HookOutdated
}

// overall is the state of an Agent whose Events have the states of events.
func overall(events map[alert.Event]setup.HookState) setup.HookState {
	count := map[setup.HookState]int{}
	for _, state := range events {
		count[state]++
	}
	switch {
	case count[setup.HookStale] > 0:
		return setup.HookStale
	case count[setup.HookOutdated] > 0:
		return setup.HookOutdated
	case count[setup.HookInstalled] == len(events):
		return setup.HookInstalled
	case count[setup.HookInstalled] > 0:
		return setup.HookPartial
	}
	return setup.HookAbsent
}

// SPDX-License-Identifier: MIT

package integrations

import (
	"bytes"
	"io/fs"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// ownFile is a file that is AgentBell's as a whole: AgentBell writes it, compares it to the
// byte, and deletes it (SPEC-Setup-001 D7 c). Copilot CLI, Kiro, Grok Build's TUI, and the
// plugins of OpenCode and Amp.
type ownFile struct {
	events []alert.Event
	// hooks name what the file holds, one line of the summary each ("agentStop hook: …").
	hooks []string
	// stale reports, for a file that isn't the one wanted, whether the program it runs is gone;
	// nil for a file whose Hooks hold no path.
	stale func(sys setup.System, now []byte) bool
	notes []string // shown while the file is there
}

// install is the change that makes the file at path want; none when it is.
func (o ownFile) install(sys setup.System, path string, want []byte) ([]edit.Change, error) {
	before, err := sys.File(path)
	if err != nil {
		return nil, err
	}
	if bytes.Equal(before, want) {
		return nil, nil
	}
	verb := "add "
	if before != nil {
		verb = "update "
	}
	change := edit.Change{Path: path, Format: edit.FormatOwn, Before: before, After: want, Mode: 0o644}
	for _, hook := range o.hooks {
		change.Summary = append(change.Summary, verb+hook)
	}
	return []edit.Change{change}, nil
}

// remove is the change that deletes the file at path; none when there is none.
func (o ownFile) remove(sys setup.System, path string) ([]edit.Change, error) {
	before, err := sys.File(path)
	if err != nil || before == nil {
		return nil, err
	}
	change := edit.Change{Path: path, Format: edit.FormatOwn, Before: before}
	for _, hook := range o.hooks {
		change.Summary = append(change.Summary, "remove "+hook)
	}
	return []edit.Change{change}, nil
}

// check is the state of the file at path: installed when it is want, outdated when it is
// anything else (another program path, another program's file, broken, empty), stale when the
// program it runs is gone.
func (o ownFile) check(sys setup.System, path string, want []byte) setup.HookStatus {
	st := setup.HookStatus{Files: []string{path}, Events: map[alert.Event]setup.HookState{}}
	now, err := sys.File(path)
	if err != nil {
		st.State, st.Problem = setup.HookBlocked, edit.CodeParse
		return st
	}
	state := setup.HookAbsent
	switch {
	case now == nil:
	case bytes.Equal(now, want):
		state = setup.HookInstalled
	case o.stale != nil && o.stale(sys, now):
		state = setup.HookStale
	default:
		state = setup.HookOutdated
	}
	for _, e := range o.events {
		st.Events[e] = state
	}
	st.State = state
	if state != setup.HookAbsent {
		st.Notes = o.notes
	}
	return st
}

// gone reports whether the program at path doesn't exist; false for "".
func gone(sys setup.System, path string) bool {
	if path == "" {
		return false
	}
	_, err := sys.Stat(path)
	return err != nil
}

// blockFile is a file AgentBell changes with a block of its own: TOML (Kimi Code, Mistral Vibe),
// YAML (Aider) and scripts (Cline).
type blockFile struct {
	format edit.Format
	pos    edit.BlockPos
	check  func([]byte) error // nil for scripts
	mode   fs.FileMode        // of a new file
	// start is what a file AgentBell makes holds besides the block (a script's first line); a
	// file left with only that when the block goes is deleted, unless it was there before.
	start  []byte
	events []alert.Event
	hooks  []string // one summary line each
}

// install is the change that gives the file at path the block body; none when it has it.
func (b blockFile) install(sys setup.System, path, body string) ([]edit.Change, error) {
	before, err := sys.File(path)
	if err != nil {
		return nil, err
	}
	if b.check != nil && before != nil {
		if err := b.check(before); err != nil {
			return nil, &edit.Error{Code: edit.CodeParse, Path: path, Message: "it can't be read as " + string(b.format)}
		}
	}
	now, has := edit.HasBlock(before)
	if has && now == body {
		return nil, nil
	}
	start := before
	if start == nil {
		start = b.start
	}
	after, err := edit.SetBlock(start, body, b.pos, b.check)
	if err != nil {
		return nil, edit.At(path, err)
	}
	verb := "add "
	if has {
		verb = "update "
	}
	change := edit.Change{Path: path, Format: b.format, Before: before, After: after, Mode: b.mode}
	for _, hook := range b.hooks {
		change.Summary = append(change.Summary, verb+hook)
	}
	return []edit.Change{change}, nil
}

// remove is the change that takes the block out of the file at path; none when it has none. A
// file AgentBell made, left with nothing of the user's, is deleted.
func (b blockFile) remove(sys setup.System, path string) ([]edit.Change, error) {
	before, err := sys.File(path)
	if err != nil {
		return nil, err
	}
	if _, has := edit.HasBlock(before); !has {
		return nil, nil
	}
	backup, err := sys.File(path + edit.BackupSuffix)
	if err != nil {
		return nil, err
	}
	change := edit.Change{Path: path, Format: b.format, Before: before, Mode: b.mode}
	if left := edit.RemoveBlock(before); backup != nil || (len(left) > 0 && !bytes.Equal(left, b.start)) {
		change.After = left
	}
	for _, hook := range b.hooks {
		change.Summary = append(change.Summary, "remove "+hook)
	}
	return []edit.Change{change}, nil
}

// state is the state of the block of the file at path: blocked when the file can't be read as
// its format.
func (b blockFile) state(sys setup.System, path, body string) setup.HookStatus {
	st := setup.HookStatus{Files: []string{path}, Events: map[alert.Event]setup.HookState{}}
	now, err := sys.File(path)
	if err == nil && b.check != nil && now != nil {
		err = b.check(now)
	}
	if err != nil {
		st.State, st.Problem = setup.HookBlocked, edit.CodeParse
		return st
	}
	state := setup.HookAbsent
	if got, has := edit.HasBlock(now); has {
		state = setup.HookOutdated
		if got == body {
			state = setup.HookInstalled
		}
	}
	for _, e := range b.events {
		st.Events[e] = state
	}
	st.State = state
	return st
}

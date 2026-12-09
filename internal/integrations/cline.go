// SPDX-License-Identifier: MIT

package integrations

import (
	"bufio"
	"bytes"
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// cline is Cline, its VS Code extension and its CLI. Checked against the extension 4.1.28, the CLI
// 3.0.76 and their source on 2026-12-09: the extension reads hook scripts only from
// <Documents>/Cline/Hooks, the CLI from there and from ~/.cline/hooks, so AgentBell writes only
// the first (D9); a script is named after its hook, extensionless and executable on Unix,
// TaskComplete.ps1 on Windows; TaskComplete runs in both, TaskError only in the CLI; there is no
// hook for waiting; the extension waits up to 30 s for a script, the CLI doesn't wait; hooks are
// on unless the user turns them off (Q11).
type cline struct{}

const clineID = "cline"

func (cline) AgentID() string     { return clineID }
func (cline) AgentName() string   { return "Cline" }
func (cline) Tier() setup.Tier    { return setup.TierShould }
func (cline) Unsupported() string { return "" }

// Host is never true: Cline sets nothing in a Hook's environment that only it would.
func (cline) Host(func(string) string) (isHost bool, session string) { return false, "" }

func (cline) Overlaps(context.Context, setup.System) []string         { return nil }
func (cline) OwnNotifications(context.Context, setup.System) []string { return nil }

// Map is the shared one: AgentBell's line reads no payload, so the Hook's Event stands.
func (cline) Map(in alert.HookInput) (alert.Mapped, bool) { return sharedMap(in), true }

// documents is the user's Documents folder as Cline finds it: the one Windows names (OneDrive
// included), XDG_DOCUMENTS_DIR on Linux, else ~/Documents.
func (cline) documents(sys setup.System) string {
	if sys.Documents != nil {
		if dir := sys.Documents(); dir != "" {
			return dir
		}
	}
	if sys.GOOS != "windows" && sys.GOOS != "darwin" {
		if dir := xdgDocuments(sys); dir != "" {
			return dir
		}
	}
	return filepath.Join(sys.Home, "Documents")
}

// xdgDocuments is XDG_DOCUMENTS_DIR from the user's user-dirs.dirs; "" without one.
func xdgDocuments(sys setup.System) string {
	config := sys.Getenv("XDG_CONFIG_HOME")
	if !strings.HasPrefix(config, "/") {
		config = filepath.Join(sys.Home, ".config")
	}
	b, err := sys.File(filepath.Join(config, "user-dirs.dirs"))
	if err != nil || b == nil {
		return ""
	}
	dir := ""
	lines := bufio.NewScanner(bytes.NewReader(b))
	for lines.Scan() {
		value, ok := strings.CutPrefix(strings.TrimSpace(lines.Text()), "XDG_DOCUMENTS_DIR=")
		if !ok {
			continue
		}
		value = strings.Trim(value, `"`)
		switch {
		case value == "$HOME":
			dir = sys.Home
		case strings.HasPrefix(value, "$HOME/"):
			dir = filepath.Join(sys.Home, filepath.FromSlash(value[len("$HOME/"):]))
		case strings.HasPrefix(value, "/"):
			dir = filepath.FromSlash(value)
		}
	}
	return dir
}

func (c cline) dir(sys setup.System) string { return filepath.Join(c.documents(sys), "Cline") }

func (c cline) Detect(ctx context.Context, sys setup.System) setup.Detection {
	if found := detectDir(ctx, sys, "cline", []string{"cline", "--version"}, c.dir(sys)); found.Installed {
		return found
	}
	extensions := filepath.Join(sys.Home, ".vscode", "extensions")
	entries, _ := sys.ReadDir(extensions)
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(strings.ToLower(e.Name()), "saoudrizwan.claude-dev-") {
			return setup.Detection{Installed: true, Evidence: filepath.Join(extensions, e.Name()) + " exists"}
		}
	}
	return setup.Detection{}
}

// clineHooks are AgentBell's scripts: Cline's hook and the Event.
var clineHooks = []struct {
	name  string
	event alert.Event
}{
	{"TaskComplete", alert.EventDone},
	{"TaskError", alert.EventError},
}

// script is the file of one hook, and how AgentBell changes it: after the shebang of a Unix
// script, before everything in a PowerShell one, so that it runs even when the user's lines exit
// early (D9).
func (c cline) script(sys setup.System, i int) (path string, block blockFile) {
	h := clineHooks[i]
	block = blockFile{format: edit.FormatScript, pos: edit.BlockAfterFirstLine, events: []alert.Event{h.event},
		hooks: []string{h.name + " hook: " + strings.Join(alert.NotifyArgs(clineID, h.event), " ")}}
	name := h.name
	if sys.GOOS == "windows" {
		name += ".ps1"
		block.mode = 0o644
	} else {
		block.mode = 0o755
		block.start = []byte("#!/bin/sh\n")
	}
	return filepath.Join(c.dir(sys), "Hooks", name), block
}

// body is AgentBell's line in a script. It reads no stdin, so the user's lines still get the
// whole payload, and it never stops the script, even without agentbell on PATH (D9).
func (cline) body(sys setup.System, cmd setup.HookCommand, e alert.Event) string {
	if sys.GOOS == "windows" {
		return "try { $null | " + cmd.Line(clineID, e) + " } catch { }\n"
	}
	return cmd.Line(clineID, e) + " </dev/null || true\n"
}

// shells are the interpreters whose scripts AgentBell's Unix line can go into.
var shells = []string{"sh", "bash", "dash", "zsh", "ksh", "ash"}

// shellScript reports whether b starts with the #! line of a POSIX shell, directly or through
// env.
func shellScript(b []byte) bool {
	first, _, _ := strings.Cut(string(b), "\n")
	words, ok := strings.CutPrefix(strings.TrimSpace(first), "#!")
	fields := strings.Fields(words)
	if !ok || len(fields) == 0 {
		return false
	}
	program := filepath.Base(fields[0])
	if program == "env" {
		if fields = fields[1:]; len(fields) > 0 && fields[0] == "-S" {
			fields = fields[1:]
		}
		if len(fields) == 0 {
			return false
		}
		program = fields[0]
	}
	return slices.Contains(shells, program)
}

// keepsFirst reports whether a PowerShell script starts with what must stay first in it
// (param(), [CmdletBinding()], using): then AgentBell's block goes at its end.
func keepsFirst(b []byte) bool {
	inHelp := false
	for line := range strings.SplitSeq(string(b), "\n") {
		line = strings.ToLower(strings.TrimSpace(line))
		switch {
		case inHelp:
			inHelp = !strings.Contains(line, "#>")
		case strings.HasPrefix(line, "<#"):
			inHelp = !strings.Contains(line[2:], "#>")
		case line == "" || strings.HasPrefix(line, "#"):
		default:
			return strings.HasPrefix(line, "param") || strings.HasPrefix(line, "[cmdletbinding") || strings.HasPrefix(line, "using ")
		}
	}
	return false
}

func (c cline) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	var changes []edit.Change
	for i, h := range clineHooks {
		path, block := c.script(sys, i)
		before, err := sys.File(path)
		if err != nil {
			return nil, err
		}
		_, has := edit.HasBlock(before)
		switch {
		case before == nil || has:
		case sys.GOOS != "windows" && !shellScript(before):
			// Another language's script, or a program: a shell line would break it.
			return nil, &edit.Error{Code: edit.CodeConflict, Path: path, Message: "it isn't a shell script (its first line doesn't name sh, bash, dash, zsh, ksh or ash), so AgentBell can't add its line to it"}
		case sys.GOOS == "windows" && keepsFirst(before):
			block.pos = edit.BlockAtEnd
		}
		change, err := block.install(sys, path, c.body(sys, cmd, h.event))
		if err != nil {
			return nil, err
		}
		changes = append(changes, change...)
	}
	return changes, nil
}

func (c cline) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	var changes []edit.Change
	for i := range clineHooks {
		path, block := c.script(sys, i)
		change, err := block.remove(sys, path)
		if err != nil {
			return nil, err
		}
		changes = append(changes, change...)
	}
	return changes, nil
}

func (c cline) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	st := setup.HookStatus{Events: map[alert.Event]setup.HookState{}}
	for i, h := range clineHooks {
		path, block := c.script(sys, i)
		one := block.state(sys, path, c.body(sys, cmd, h.event))
		st.Files = append(st.Files, path)
		if one.State == setup.HookBlocked {
			st.State, st.Problem = setup.HookBlocked, one.Problem
			return st
		}
		st.Events[h.event] = one.Events[h.event]
	}
	st.State = overall(st.Events)
	return st
}

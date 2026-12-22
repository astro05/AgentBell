// SPDX-License-Identifier: MIT

package integrations

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// aider is Aider. Checked against Aider 0.86.2, its notifications and configuration documentation
// and its source on 2026-12-09: notifications-command runs through the shell, with no payload,
// each time Aider waits at a prompt after a response, whether the turn is over or it asks a
// question; ~/.aider.conf.yml is read first, then the git root's and the current folder's, and
// the last one read wins (D11, Q9).
type aider struct{}

const aiderID = "aider"

func (aider) AgentID() string     { return aiderID }
func (aider) AgentName() string   { return "Aider" }
func (aider) Tier() setup.Tier    { return setup.TierShould }
func (aider) Unsupported() string { return "" }

// Host is never true: Aider sets nothing in the command's environment that only it would.
func (aider) Host(func(string) string) (isHost bool, session string) { return false, "" }

func (aider) Overlaps(context.Context, setup.System) []string         { return nil }
func (aider) OwnNotifications(context.Context, setup.System) []string { return nil }

// Map: Aider can't tell the end of a turn from a question, so its Hook says waiting (D11).
func (aider) Map(in alert.HookInput) (alert.Mapped, bool) { return sharedMap(in), true }

func (aider) file(sys setup.System) string { return filepath.Join(sys.Home, ".aider.conf.yml") }

func (aider) Detect(ctx context.Context, sys setup.System) setup.Detection {
	return detectDir(ctx, sys, "aider", []string{"aider", "--version"})
}

// body is the block. A line that names agentbell by a quoted path (SPEC-Setup-001 D29) begins
// with a quote, which YAML would read as the start of a string: that line is written as a YAML
// double-quoted string, whose escapes are those of strconv.Quote.
func (aider) body(cmd setup.HookCommand) string {
	line := cmd.Line(aiderID, alert.EventWaiting)
	if strings.HasPrefix(line, "'") {
		line = strconv.Quote(line)
	}
	return "notifications: true\nnotifications-command: " + line + "\n"
}

var aiderBlock = blockFile{
	format: edit.FormatYAML, pos: edit.BlockAtEnd, check: edit.CheckYAML, mode: 0o644,
	events: []alert.Event{alert.EventWaiting},
	hooks:  []string{"notifications-command: " + strings.Join(alert.NotifyArgs(aiderID, alert.EventWaiting), " ")},
}

// aiderKeys are the keys of the block; the user's file may set none of them itself (D11).
// Aider reads them with a dash or an underscore.
var aiderKeys = []string{"notifications-command", "notifications_command", "notifications"}

// conflict is the key of the block that the user's file sets itself, outside the block; "" when
// none.
func (aider) conflict(before []byte) string {
	var top map[string]any
	if yaml.Unmarshal(edit.RemoveBlock(before), &top) != nil {
		return ""
	}
	for _, key := range aiderKeys {
		if _, set := top[key]; set {
			return key
		}
	}
	return ""
}

func (a aider) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	path := a.file(sys)
	before, err := sys.File(path)
	if err != nil {
		return nil, err
	}
	if key := a.conflict(before); key != "" {
		return nil, &edit.Error{Code: edit.CodeConflict, Path: path, Message: "the file already sets " + key + "; remove it to let AgentBell set it, or keep yours"}
	}
	return aiderBlock.install(sys, path, a.body(cmd))
}

func (a aider) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	return aiderBlock.remove(sys, a.file(sys))
}

const aiderProjectNote = "A project's own .aider.conf.yml can override these settings"

func (a aider) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	st := aiderBlock.state(sys, a.file(sys), a.body(cmd))
	if st.State != setup.HookAbsent && st.State != setup.HookBlocked {
		st.Notes = []string{aiderProjectNote}
	}
	return st
}

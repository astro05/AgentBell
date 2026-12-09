// SPDX-License-Identifier: MIT

package integrations

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// vibe is Mistral Vibe. Checked against Mistral Vibe 3.2.1, its hooks documentation and its source
// on 2026-12-09: hooks are [[hooks]] tables of hooks.toml with a name that must be unique, type
// "notification", match, command and timeout (seconds); the notifications are turn_completed,
// approval_requested, question_asked and turn_failed; changes apply from the next session; commands
// run through Git Bash or PowerShell on Windows and /bin/sh elsewhere; enable_notifications in
// config.toml is on unless false (Q9).
type vibe struct{}

const vibeID = "vibe"

func (vibe) AgentID() string     { return vibeID }
func (vibe) AgentName() string   { return "Mistral Vibe" }
func (vibe) Tier() setup.Tier    { return setup.TierShould }
func (vibe) Unsupported() string { return "" }

// Host is never true: Vibe sets nothing in a Hook's environment that only it would.
func (vibe) Host(func(string) string) (isHost bool, session string) { return false, "" }

func (vibe) Overlaps(context.Context, setup.System) []string { return nil }

func (vibe) Map(in alert.HookInput) (alert.Mapped, bool) { return sharedMap(in), true }

func (vibe) dir(sys setup.System) string {
	if dir := sys.Getenv("VIBE_HOME"); dir != "" {
		return dir
	}
	return filepath.Join(sys.Home, ".vibe")
}

func (v vibe) file(sys setup.System) string { return filepath.Join(v.dir(sys), "hooks.toml") }

func (v vibe) Detect(ctx context.Context, sys setup.System) setup.Detection {
	return detectDir(ctx, sys, "vibe", []string{"vibe", "--version"}, v.dir(sys))
}

// vibeHooks are AgentBell's entries: Vibe's notification, the entry's name, and the Event.
var vibeHooks = []struct {
	match, name string
	event       alert.Event
}{
	{"turn_completed", "agentbell-done", alert.EventDone},
	{"approval_requested", "agentbell-waiting", alert.EventWaiting},
	{"question_asked", "agentbell-question", alert.EventWaiting},
	{"turn_failed", "agentbell-error", alert.EventError},
}

// vibeTimeout is how long Vibe lets the Hook run, in seconds.
const vibeTimeout = 10

func (vibe) body(cmd setup.HookCommand) string {
	var b strings.Builder
	for i, h := range vibeHooks {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "[[hooks]]\nname = %q\ntype = \"notification\"\nmatch = %q\ncommand = %s\ntimeout = %d\n",
			h.name, h.match, strconv.Quote(cmd.Line(vibeID, h.event)), vibeTimeout)
	}
	return b.String()
}

var vibeBlock = func() blockFile {
	b := blockFile{format: edit.FormatTOML, pos: edit.BlockAtEnd, check: edit.CheckTOML, mode: 0o644,
		events: []alert.Event{alert.EventDone, alert.EventWaiting, alert.EventError}}
	for _, h := range vibeHooks {
		b.hooks = append(b.hooks, h.match+" hook: "+strings.Join(alert.NotifyArgs(vibeID, h.event), " "))
	}
	return b
}()

func (v vibe) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	return vibeBlock.install(sys, v.file(sys), v.body(cmd))
}

func (v vibe) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	return vibeBlock.remove(sys, v.file(sys))
}

func (v vibe) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	return vibeBlock.state(sys, v.file(sys), v.body(cmd))
}

// OwnNotifications reads enable_notifications in config.toml, which is on unless false.
func (v vibe) OwnNotifications(_ context.Context, sys setup.System) []string {
	if !present(sys, "vibe", v.dir(sys)) {
		return nil
	}
	b, err := sys.File(filepath.Join(v.dir(sys), "config.toml"))
	if err != nil {
		return nil
	}
	if b != nil {
		cfg, err := readTOML(b)
		if err != nil || isFalse(cfg["enable_notifications"]) {
			return nil
		}
	}
	return []string{"Mistral Vibe enable_notifications"}
}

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

// kimiCode is Kimi Code CLI 2.x. Checked against Kimi Code 2.9.1, its hooks and configuration
// documentation and its source on 2026-12-09: hooks are [[hooks]] tables of config.toml with
// event, command, timeout (seconds) and an optional matcher, and a table with any other key makes
// Kimi drop every hook (D12); the file is watched, so no restart; commands run through cmd.exe on
// Windows. The archived 1.x (~/.kimi) installs a program named kimi too, so only the home folder
// tells 2.x apart (Q9).
type kimiCode struct{}

const kimiCodeID = "kimi-code"

func (kimiCode) AgentID() string     { return kimiCodeID }
func (kimiCode) AgentName() string   { return "Kimi Code CLI" }
func (kimiCode) Tier() setup.Tier    { return setup.TierShould }
func (kimiCode) Unsupported() string { return "" }

// Host is never true: Kimi Code sets nothing in a Hook's environment that only it would.
func (kimiCode) Host(func(string) string) (isHost bool, session string) { return false, "" }

func (kimiCode) Overlaps(context.Context, setup.System) []string         { return nil }
func (kimiCode) OwnNotifications(context.Context, setup.System) []string { return nil }

func (kimiCode) Map(in alert.HookInput) (alert.Mapped, bool) { return sharedMap(in), true }

func (kimiCode) dir(sys setup.System) string {
	if dir := sys.Getenv("KIMI_CODE_HOME"); dir != "" {
		return dir
	}
	return filepath.Join(sys.Home, ".kimi-code")
}

func (k kimiCode) file(sys setup.System) string { return filepath.Join(k.dir(sys), "config.toml") }

// kimiLegacy is what Detect says when only the archived Kimi CLI 1.x is there (D12).
const kimiLegacy = "Kimi CLI 1.x (archived) found; AgentBell supports Kimi Code 2.x"

func (k kimiCode) Detect(ctx context.Context, sys setup.System) setup.Detection {
	if info, err := sys.Stat(k.dir(sys)); err == nil && info.IsDir() {
		found := setup.Detection{Installed: true, Evidence: k.dir(sys) + " exists"}
		if _, err := sys.LookPath("kimi"); err == nil {
			found.Version = sys.Version(ctx, []string{"kimi", "--version"})
		}
		return found
	}
	if _, err := sys.Stat(filepath.Join(sys.Home, ".kimi", "config.toml")); err == nil {
		return setup.Detection{Evidence: kimiLegacy}
	}
	return setup.Detection{}
}

// kimiEvents are Kimi's hook events for each Event, in the order of the block.
var kimiEvents = []hookList{
	{alert.EventDone, "Stop", "", false},
	{alert.EventWaiting, "PermissionRequest", "", false},
	{alert.EventError, "StopFailure", "", false},
	// The start hooks (SPEC-Integrations-001 D16): the prompt, and every tool call, no matcher.
	{alert.EventRunning, "UserPromptSubmit", "", false},
	{alert.EventRunning, "PreToolUse", "", false},
}

// kimiTimeout is how long Kimi lets the Hook run, in seconds.
const kimiTimeout = 10

// body is AgentBell's block: one [[hooks]] table per Event, with no key but these three (D12).
func (kimiCode) body(cmd setup.HookCommand) string {
	var b strings.Builder
	for i, l := range kimiEvents {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "[[hooks]]\nevent = %q\ncommand = %s\ntimeout = %d\n", l.name, strconv.Quote(cmd.Line(kimiCodeID, l.event)), kimiTimeout)
	}
	return b.String()
}

var kimiBlock = func() blockFile {
	b := blockFile{format: edit.FormatTOML, pos: edit.BlockAtEnd, check: edit.CheckTOML, mode: 0o644}
	for _, l := range kimiEvents {
		b.events = append(b.events, l.event)
		b.hooks = append(b.hooks, l.name+" hook: "+strings.Join(alert.NotifyArgs(kimiCodeID, l.event), " "))
	}
	return b
}()

func (k kimiCode) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	return kimiBlock.install(sys, k.file(sys), k.body(cmd))
}

func (k kimiCode) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	return kimiBlock.remove(sys, k.file(sys))
}

func (k kimiCode) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	return kimiBlock.state(sys, k.file(sys), k.body(cmd))
}

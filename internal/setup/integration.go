// SPDX-License-Identifier: MIT

// Package setup puts AgentBell's Hooks into the files of Agents and takes them out again
// (SPEC-Setup-001): the Integration contract every Agent implements, the selection and planning
// of changes, and the setup, uninstall and status commands. Only setup/edit writes.
package setup

import (
	"context"
	"errors"
	"io/fs"
	"strings"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// Tier says how far AgentBell supports an Agent.
type Tier string

// The tiers of the catalogue (SPEC-Integrations-001 §3.1).
const (
	TierMust        Tier = "must"
	TierShould      Tier = "should"
	TierUnsupported Tier = "unsupported"
)

// Integration is one Agent as Setup and Alert see it.
type Integration interface {
	alert.EventMapper // AgentID, AgentName, Host, Map (SPEC-Alert-001 §3.1)
	Tier() Tier
	// Unsupported is the reason this Agent can't have a Hook (e.g. "Roo Code has no hook
	// mechanism; it has its own sound settings"), or "" when it can.
	Unsupported() string
	Detect(ctx context.Context, sys System) Detection
	// Install returns the changes that make this Agent's Hooks match cmd: none when they already
	// do. It reads files only through sys. Errors: E_PARSE, E_CONFLICT.
	Install(ctx context.Context, sys System, cmd HookCommand) ([]edit.Change, error)
	// Remove returns the changes that remove every AgentBell Hook of this Agent. Errors: E_PARSE.
	Remove(ctx context.Context, sys System) ([]edit.Change, error)
	Check(ctx context.Context, sys System, cmd HookCommand) HookStatus
	// Overlaps lists the AgentIDs whose Hooks this Agent also runs, as configured now (D8).
	Overlaps(ctx context.Context, sys System) []string
	// OwnNotifications lists this Agent's built-in sound or notification settings that are on,
	// e.g. "Codex tui.notifications" (plan D22). Read-only.
	OwnNotifications(ctx context.Context, sys System) []string
}

// System is everything an Integration may read. Tests inject all of it.
type System struct {
	GOOS     string
	Home     string
	Getenv   func(string) string
	LookPath func(string) (string, error)
	ReadFile func(string) ([]byte, error) // refuses files over 8 MiB
	Stat     func(string) (fs.FileInfo, error)
	ReadDir  func(string) ([]fs.DirEntry, error)
	// Version runs argv (e.g. ["codex", "--version"]) through platform.RunBounded, capped at 2 s,
	// and returns its first line of output, or "".
	Version func(ctx context.Context, argv []string) string
	// Documents is the user's Documents folder as the OS names it (Windows: FOLDERID_Documents,
	// which may be redirected to OneDrive); "" when it names none. nil: the same as "".
	Documents func() string
}

// File reads one of an Agent's files for an Integration: nil without an error when there is no
// such file, and E_PARSE, naming the file, when it is there and can't be read or is too big.
func (s System) File(path string) ([]byte, error) {
	b, err := s.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case errors.Is(err, ErrTooLarge):
		return nil, &edit.Error{Code: edit.CodeParse, Path: path, Message: "the file is too large (over 8 MiB)"}
	case err != nil:
		return nil, &edit.Error{Code: edit.CodeParse, Path: path, Message: "the file can't be opened"}
	}
	if b == nil {
		b = []byte{} // a file that is there and empty
	}
	return b, nil
}

// ErrTooLarge is what a System's ReadFile answers for a file over edit.MaxFileSize.
var ErrTooLarge = errors.New("the file is over 8 MiB")

// Detection is what Detect found of an Agent on this machine.
type Detection struct {
	Installed bool
	Version   string // "" if unknown or not asked
	Evidence  string // what was found, e.g. "codex on PATH" or "~/.kiro exists"
}

// HookCommand is how a Hook calls AgentBell (SPEC-Setup-001 D6).
type HookCommand struct {
	Exe string // absolute path of the agentbell executable for argv forms

	used *usage // what the Integration at work asked for; nil outside Setup's commands
}

// usage records which forms of the Hook command an Integration built.
type usage struct{ line bool }

// Argv is the Hook as a program and its arguments, for Agents that run a Hook without a shell.
func (h HookCommand) Argv(agentID string, e alert.Event) []string {
	return append([]string{h.Exe}, alert.NotifyArgs(agentID, e)...)
}

// Line is the Hook as a shell command line. It names the program plainly, agentbell, which must
// be on PATH: no shell needs to quote it, and no upgrade changes it.
func (h HookCommand) Line(agentID string, e alert.Event) string {
	if h.used != nil {
		h.used.line = true
	}
	return "agentbell " + strings.Join(alert.NotifyArgs(agentID, e), " ")
}

// HookState is the state of an Agent's Hooks, or of one of them.
type HookState string

// The states of a Hook.
const (
	HookAbsent      HookState = "absent"      // no AgentBell Hook
	HookInstalled   HookState = "installed"   // every Event the Agent offers has a current Hook
	HookOutdated    HookState = "outdated"    // a Marker entry exists but differs from Install's result
	HookStale       HookState = "stale"       // an argv Hook's program doesn't exist any more
	HookNeedsTrust  HookState = "needs-trust" // installed, but the Agent won't run it until the user trusts it (Codex)
	HookPartial     HookState = "partial"     // some of the Agent's Events have a Hook, some don't
	HookBlocked     HookState = "blocked"     // the file can't be read or parsed (Problem holds the code)
	HookUnsupported HookState = "unsupported" // the Agent can't have a Hook
)

// HookStatus is what Check found.
type HookStatus struct {
	State   HookState
	Events  map[alert.Event]HookState // the Events this Agent offers
	Files   []string                  // the files its Hooks live in
	Notes   []string                  // shown after setup and in status, e.g. "Trust the hook once in Codex: run /hooks"
	Problem string                    // E_ code when State is blocked or stale
}

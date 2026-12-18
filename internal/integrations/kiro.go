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

// kiro is Kiro, its IDE and its CLI. Checked against Kiro IDE 1.6.42, Kiro CLI 3.10.0 and their
// hooks documentation on 2026-12-09: both read every *.json file of ~/.kiro/hooks, version "v1"
// with a list of hooks (name, trigger, action, timeout in seconds); the triggers Stop and
// PermissionRequest, the latter from IDE 1.4.236 and CLI 3.4.0; there is no trigger for an error
// (Q10).
type kiro struct{}

const kiroID = "kiro"

func (kiro) AgentID() string     { return kiroID }
func (kiro) AgentName() string   { return "Kiro" }
func (kiro) Tier() setup.Tier    { return setup.TierShould }
func (kiro) Unsupported() string { return "" }

// Host is never true: Kiro sets nothing in a Hook's environment that only it would.
func (kiro) Host(func(string) string) (isHost bool, session string) { return false, "" }

func (kiro) Overlaps(context.Context, setup.System) []string         { return nil }
func (kiro) OwnNotifications(context.Context, setup.System) []string { return nil }

func (kiro) Map(in alert.HookInput) (alert.Mapped, bool) { return sharedMap(in), true }

func (kiro) dir(sys setup.System) string { return filepath.Join(sys.Home, ".kiro") }

func (k kiro) file(sys setup.System) string {
	return filepath.Join(k.dir(sys), "hooks", "agentbell.json")
}

func (k kiro) Detect(ctx context.Context, sys setup.System) setup.Detection {
	if found := detectDir(ctx, sys, "kiro-cli", []string{"kiro-cli", "--version"}); found.Installed {
		return found
	}
	return detectDir(ctx, sys, "kiro", nil, k.dir(sys))
}

// kiroHooks are AgentBell's hooks: the name, Kiro's trigger and the Event.
var kiroHooks = []struct {
	name, trigger string
	event         alert.Event
}{
	{"agentbell-done", "Stop", alert.EventDone},
	{"agentbell-waiting", "PermissionRequest", alert.EventWaiting},
	// The start hooks (SPEC-Integrations-001 D16): the prompt, and every tool call, no matcher.
	{"agentbell-running-prompt", "UserPromptSubmit", alert.EventRunning},
	{"agentbell-running-tool", "PreToolUse", alert.EventRunning},
}

// kiroTimeout is how long Kiro lets the Hook run, in seconds.
const kiroTimeout = 10

type kiroAction struct {
	Type    string `json:"type"`
	Command string `json:"command"`
}

type kiroHook struct {
	Name    string     `json:"name"`
	Trigger string     `json:"trigger"`
	Action  kiroAction `json:"action"`
	Timeout int        `json:"timeout"`
}

// content is AgentBell's file.
func (kiro) content(cmd setup.HookCommand) []byte {
	file := struct {
		Version string     `json:"version"`
		Hooks   []kiroHook `json:"hooks"`
	}{Version: "v1"}
	for _, h := range kiroHooks {
		file.Hooks = append(file.Hooks, kiroHook{Name: h.name, Trigger: h.trigger, Action: kiroAction{"command", cmd.Line(kiroID, h.event)}, Timeout: kiroTimeout})
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(file) // strings and numbers: it can't fail
	return out.Bytes()
}

const kiroVersionNote = "Permission alerts need Kiro IDE 1.4.236+ or Kiro CLI 3.4.0+"

var kiroOwn = func() ownFile {
	o := ownFile{events: []alert.Event{alert.EventDone, alert.EventWaiting, alert.EventRunning}, notes: []string{kiroVersionNote}}
	for _, h := range kiroHooks {
		o.hooks = append(o.hooks, h.trigger+" hook: "+strings.Join(alert.NotifyArgs(kiroID, h.event), " "))
	}
	return o
}()

func (k kiro) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	return kiroOwn.install(sys, k.file(sys), k.content(cmd))
}

func (k kiro) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	return kiroOwn.remove(sys, k.file(sys))
}

func (k kiro) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	return kiroOwn.check(sys, k.file(sys), k.content(cmd))
}

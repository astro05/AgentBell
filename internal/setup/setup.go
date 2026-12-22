// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/applog"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// Deps is what cmd/agentbell hands Setup: the Agents, and the parts that differ per machine.
type Deps struct {
	Integrations []Integration                             // in catalogue order
	System       func(env cli.Env) System                  // what the Integrations may read
	Hook         func(env cli.Env, sys System) HookCommand // how Hooks call AgentBell (NewHookCommand)
	// RemoveAppRegistration is alert.RemoveAppRegistration: what `uninstall --purge` also undoes.
	RemoveAppRegistration func() error
	// StopTray stops a running Tray (SPEC-Tray-001 Stop), and RemoveAutostart removes its entry
	// that starts it at sign-in (SPEC-Tray-001 RemoveAutostart): what `uninstall --purge` does
	// before it deletes any folder (D26). nil: nothing to do.
	StopTray        func(ctx context.Context, env cli.Env) error
	RemoveAutostart func(env cli.Env) error
	// TurnOnTray turns the Tray on at the First setup (SPEC-Tray-001 TurnOn): its entry that starts
	// it at sign-in, and the Tray started; ErrNoTray when this desktop has no tray. nil: setup
	// doesn't offer the Tray (REQ-Setup-001 D3, D4).
	TurnOnTray func(ctx context.Context, env cli.Env) error
	// TurnOnPhone turns Phone alerts on at the First setup (SPEC-Alert-002 TurnOn): a Channel name
	// and `phone.enabled`, with nothing sent. nil: setup leaves Phone alerts alone (REQ-Setup-002
	// D1, D4).
	TurnOnPhone func(env cli.Env) error
	// Dispatch is Alerter.Dispatch: how the Wrapper gives its Alert (D12).
	Dispatch func(ctx context.Context, env cli.Env, r alert.Request) alert.Outcome
}

// Setup holds Setup's commands.
type Setup struct{ deps Deps }

// New returns a Setup that uses d.
func New(d Deps) *Setup { return &Setup{deps: d} }

// Commands returns the commands Setup adds to the command line.
func (s *Setup) Commands() []cli.Command {
	return []cli.Command{s.setupCommand(), s.uninstallCommand(), s.statusCommand(), s.runCommand()}
}

// The codes Setup gives itself (SPEC-Setup-001 §4.2), and SPEC-001's for a missing terminal.
const (
	codeNotDetected   = "E_NOT_DETECTED"
	codeUnsupported   = "E_UNSUPPORTED"
	codePartial       = "E_SETUP_PARTIAL"
	codeNotOnPath     = "E_NOT_ON_PATH"
	codeNeedsTerminal = "E_NEEDS_TERMINAL"
	codeInternal      = "E_INTERNAL"

	exitAllFailed  = 1
	exitUsage      = 2
	exitSomeFailed = 3
)

// The results of setup and uninstall for one Agent (§3.1 "setup --json").
const (
	resultInstalled = "installed"
	resultUpdated   = "updated"
	resultUpToDate  = "up-to-date"
	resultRemoved   = "removed"
	resultNothing   = "nothing-to-remove"
	resultOverlap   = "skipped-overlap"
	resultFailed    = "failed"
	wrapperHint     = "agentbell run -- <command> alerts when any command ends"
)

// work is one selected Agent on its way through setup or uninstall.
type work struct {
	in      Integration
	result  string
	code    string        // why it failed
	message string        // why it failed or was skipped, for the user
	changes []edit.Change // what is to be written
	results []edit.Result // what became of the changes, one each
	notes   []string
	line    bool // its Hooks call AgentBell by name: it has to be on PATH
}

func (w *work) fail(code, message string) *work {
	w.result, w.code, w.message = resultFailed, code, message
	return w
}

// failed turns the error of an Integration, or of a change, into the Agent's failure.
func (w *work) failed(err error, path string) *work {
	var coded *edit.Error
	if !errors.As(err, &coded) {
		// An Integration that fails without a code has a mistake in it; its text stays out.
		return w.fail(codeInternal, w.in.AgentName()+": internal error")
	}
	if coded.Path != "" {
		path = coded.Path
	}
	what := coded.Message
	if path != "" {
		what = path + ": " + what
	}
	if coded.Code == edit.CodeParse {
		what = "can't read " + what + "; fix the file or remove it, then run the command again"
	}
	return w.fail(coded.Code, w.in.AgentName()+": "+what)
}

// selection is which Agents a command line asks for.
type selection struct {
	agents string // --agents
	all    bool   // --all
}

// check refuses a selection that names Agents twice over.
func (sel selection) check() error {
	if sel.agents != "" && sel.all {
		return cli.UsageError("--agents and --all can't be used together")
	}
	return nil
}

// none reports whether the command line names no Agents: then the picker asks (D9).
func (sel selection) none() bool { return sel.agents == "" && !sel.all }

// pick returns the Integrations a checked sel names, in catalogue order. named is false for
// --all, where the caller takes the ones that fit.
func (s *Setup) pick(sel selection) (picked []Integration, named bool, err error) {
	if sel.all {
		return s.deps.Integrations, false, nil
	}
	var ids []string
	for _, in := range s.deps.Integrations {
		ids = append(ids, in.AgentID())
	}
	want := map[string]bool{}
	for _, id := range strings.Split(sel.agents, ",") {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if !slices.Contains(ids, id) {
			return nil, false, cli.UsageError(fmt.Sprintf("unknown agent %q%s; the agents are: %s",
				id, cli.Suggest(strings.ToLower(id), ids), strings.Join(ids, ", ")))
		}
		want[id] = true // named twice is named once
	}
	if len(want) == 0 {
		return nil, false, cli.UsageError("--agents needs at least one agent")
	}
	for _, in := range s.deps.Integrations {
		if want[in.AgentID()] {
			picked = append(picked, in)
		}
	}
	return picked, true, nil
}

// find returns the Integration of the Agent id; nil when there is none.
func (s *Setup) find(id string) Integration {
	for _, in := range s.deps.Integrations {
		if in.AgentID() == id {
			return in
		}
	}
	return nil
}

// unsupported is the failure of an Agent that can't have a Hook.
func unsupported(w *work) *work {
	return w.fail(codeUnsupported, fmt.Sprintf("%s: %s Instead, %s.", w.in.AgentName(), w.in.Unsupported(), wrapperHint))
}

// apply writes every Agent's changes, or with dryRun only checks them, and takes the result into
// each work. touched says which files hold entries of AgentBell's already.
func apply(todo []*work, touched map[string]bool, dryRun bool) {
	for _, w := range todo {
		if w.result == resultFailed || len(w.changes) == 0 {
			continue
		}
		for i := range w.changes {
			w.changes[i].NoBackup = touched[w.changes[i].Path]
		}
		w.results = edit.Apply(w.changes, edit.ApplyOptions{DryRun: dryRun})
		for _, r := range w.results {
			if r.Err != nil {
				w.failed(r.Err, r.Path)
				break
			}
		}
	}
}

// logWork writes one record per Agent: what the command did for it. Never a file's content.
func logWork(env cli.Env, cmd string, todo []*work) {
	for _, w := range todo {
		level := applog.Info
		if w.result == resultFailed {
			level = applog.Error
		}
		env.Log.Write(applog.Record{Level: level, Cmd: cmd, Agent: w.in.AgentID(), Outcome: w.result, Code: w.code})
	}
}

// verdict is the command's error when Agents failed: exit 3 for some, 1 for all (§3.2).
func verdict(todo []*work) error {
	failed := 0
	for _, w := range todo {
		if w.result == resultFailed {
			failed++
		}
	}
	if failed == 0 {
		return nil
	}
	exit := exitSomeFailed
	if failed == len(todo) {
		exit = exitAllFailed
	}
	return &cli.Error{Code: codePartial, Exit: exit, Message: fmt.Sprintf("%d of %d agents failed", failed, len(todo))}
}

// pending reports whether anything is to be written.
func pending(todo []*work) bool {
	for _, w := range todo {
		if w.result != resultFailed && len(w.changes) > 0 {
			return true
		}
	}
	return false
}

// confirmed asks before anything is written, unless --yes was given. Answering no is no error.
func confirmed(_ context.Context, env cli.Env, yes bool) (bool, error) {
	if yes {
		return true, nil
	}
	return env.Confirm("Apply these changes?", "--yes")
}

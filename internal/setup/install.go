// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"flag"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/astro05/AgentBell/internal/cli"
)

// options are the flags setup and uninstall share.
type options struct {
	sel             selection
	includeOverlaps bool // setup only
	purge           bool // uninstall only
	dryRun          bool
	yes             bool
	asJSON          bool
}

func (o *options) flags(fs *flag.FlagSet) {
	fs.StringVar(&o.sel.agents, "agents", "", "")
	fs.BoolVar(&o.sel.all, "all", false, "")
	fs.BoolVar(&o.dryRun, "dry-run", false, "")
	fs.BoolVar(&o.yes, "yes", false, "")
	fs.BoolVar(&o.asJSON, "json", false, "")
}

func (s *Setup) setupCommand() cli.Command {
	var o options
	return cli.Command{
		Name:    "setup",
		Group:   cli.GroupAgents,
		Summary: "Add AgentBell's hooks to your agents",
		Usage: `Usage: agentbell setup [--agents <id,…> | --all] [--include-overlaps] [--dry-run] [--yes] [--json]

Adds AgentBell's hooks to the settings of the agents you pick, so that each of
them calls AgentBell when it finishes, needs you, or stops on an error. Without
--agents or --all it shows the agents to pick from, with those that are
installed or have the hook ticked; an agent you untick has its hook taken out.
Run again, it changes only what is out of date. Each file is backed up once, as
<file>.agentbell.bak, before its first change. 'agentbell status' lists the
agents and their IDs; 'agentbell uninstall' takes the hooks out again. The
first time, it also offers to turn on desktop notifications and the tray.

Flags:
  --agents <id,…>      the agents to set up, e.g. --agents claude-code,codex
  --all                every supported agent that is installed on this machine
  --include-overlaps   also add the hook of an agent that already runs the
                       hooks of another one you set up
  --dry-run            show what would change, and write nothing
  --yes                don't ask before writing; Enter in the list of agents
                       is the answer too
  --json               print one JSON document instead of text
`,
		Flags: func(fs *flag.FlagSet) {
			o.flags(fs)
			fs.BoolVar(&o.includeOverlaps, "include-overlaps", false, "")
		},
		Run: func(ctx context.Context, env cli.Env, args []string) error {
			if len(args) > 0 {
				return cli.ExtraArgument(args[0])
			}
			if err := o.sel.check(); err != nil {
				return err
			}
			yes := o.yes // the flag itself: the picker's Enter below answers only for the Hooks
			sys := s.deps.System(env)
			hook := s.deps.Hook(env, sys)
			var todo []*work
			var touched map[string]bool
			if o.sel.none() {
				if err := jsonNeedsYes(o); err != nil {
					return err
				}
				var err error
				if todo, touched, err = s.pickToSetup(ctx, env, sys, hook, o.includeOverlaps); err != nil {
					return err
				}
				o.yes = true // Enter in the picker was the answer (§3.2)
				if len(todo) == 0 && !o.asJSON {
					fmt.Fprintln(env.Stdout, "Nothing changed.")
				}
			} else {
				picked, named, err := s.pick(o.sel)
				if err != nil {
					return err
				}
				todo, touched = s.planSetup(ctx, sys, hook, picked, plan{named: named, includeOverlaps: o.includeOverlaps})
				if len(todo) == 0 && !o.asJSON {
					fmt.Fprintln(env.Stdout, "Nothing to set up: none of the agents AgentBell supports is installed here.")
				}
			}
			applied, err := s.carryOut(ctx, env, "setup", o, todo, touched, "", func() {
				// What the Agent itself says about its Hooks now, e.g. that one must be trusted.
				for _, w := range todo {
					if w.result == resultInstalled || w.result == resultUpdated || w.result == resultUpToDate {
						cmd := hook.recording()
						w.notes = w.in.Check(ctx, sys, cmd).Notes
						w.line = w.line || cmd.used.line
					}
				}
				warnNotOnPath(env, sys, hook, todo)
			})
			if applied {
				if ferr := s.firstSetup(ctx, env, yes, o.asJSON); ferr != nil {
					return ferr
				}
			}
			return err
		},
	}
}

// carryOut shows what todo would change, asks, writes, logs and reports: the part that setup and
// uninstall share. also is one more thing the command is about to delete, for the user to see
// before they are asked. after runs once the changes are written. applied is false when nothing
// was written: a dry run, or the user said no.
func (s *Setup) carryOut(ctx context.Context, env cli.Env, cmd string, o options, todo []*work, touched map[string]bool, also string, after func()) (applied bool, err error) {
	// First without writing: this names the backups, and finds a file that changed meanwhile
	// before anyone is asked.
	apply(todo, touched, true)
	out := report{env: env, cmd: cmd, asJSON: o.asJSON, dryRun: o.dryRun}
	out.summary(todo, also)
	if o.dryRun {
		out.results(todo) // and no log record: a dry run writes nothing at all (INV-07)
		return false, verdict(todo)
	}
	if pending(todo) || also != "" {
		if err := jsonNeedsYes(o); err != nil {
			return false, err
		}
		ok, err := confirmed(ctx, env, o.yes)
		if err != nil {
			return false, err
		}
		if !ok {
			fmt.Fprintln(env.Stdout, "Nothing changed.")
			return false, nil
		}
		apply(todo, touched, false)
	}
	if after != nil {
		after()
	}
	logWork(env, cmd, todo)
	out.results(todo)
	return true, verdict(todo)
}

// jsonNeedsYes refuses --json without --yes or --dry-run: nothing is shown to say yes or no to,
// as a program reads this output (Q3). Checked before the picker too, which then never opens.
func jsonNeedsYes(o options) error {
	if o.asJSON && !o.yes && !o.dryRun {
		return cli.UsageError("--json needs --yes, or --dry-run to only look")
	}
	return nil
}

// recording is h for one Integration to use: it notes which forms of the command are built.
func (h HookCommand) recording() HookCommand {
	return HookCommand{Exe: h.Exe, used: &usage{}}
}

// plan is how planSetup takes the Agents it is given.
type plan struct {
	named           bool                 // false for --all: only those that fit are taken
	includeOverlaps bool                 // --include-overlaps
	found           map[string]Detection // what Detect found already, by AgentID; nil: run it
	removing        map[string]bool      // the Agents whose Hooks this run takes out (D10)
}

// planSetup works out, for each picked Agent, what setup would do. touched names the files that
// hold AgentBell's entries already: those are not backed up again.
func (s *Setup) planSetup(ctx context.Context, sys System, hook HookCommand, picked []Integration, p plan) (todo []*work, touched map[string]bool) {
	named, found := p.named, p.found
	if found == nil {
		found = detect(ctx, sys, picked)
	}
	usable := func(in Integration) bool { return in.Unsupported() == "" && found[in.AgentID()].Installed }
	touched = map[string]bool{}
	planned := map[string]*work{} // the Agents that are being set up now
	for _, in := range picked {
		w := &work{in: in}
		switch {
		case !usable(in) && !named:
			continue // --all takes what is here and can have a Hook
		case in.Unsupported() != "":
			todo = append(todo, unsupported(w))
			continue
		case !found[in.AgentID()].Installed:
			// What Detect found instead, when it found something (Kimi CLI 1.x for Kimi Code 2.x).
			why := ""
			if evidence := found[in.AgentID()].Evidence; evidence != "" {
				why = " (" + evidence + ")"
			}
			todo = append(todo, w.fail(codeNotDetected, in.AgentName()+" isn't installed here"+why+"; install it first"))
			continue
		}
		todo = append(todo, w)
		planned[in.AgentID()] = w
		cmd := hook.recording()
		before := in.Check(ctx, sys, cmd).State
		changes, err := in.Install(ctx, sys, cmd)
		w.line = cmd.used.line
		switch {
		case err != nil:
			w.failed(err, "")
		case len(changes) == 0:
			w.result = resultUpToDate
		case before == HookAbsent:
			w.result, w.changes = resultInstalled, changes
		default:
			w.result, w.changes = resultUpdated, changes
		}
		if removals, err := in.Remove(ctx, sys); err == nil {
			for _, c := range removals {
				touched[c.Path] = true
			}
		}
	}
	if p.includeOverlaps {
		return todo, touched
	}
	// An Agent that runs the Hooks of another one gets none of its own (D8). Decided once every
	// plan is known, and from the last Agent to the first: an Agent whose own setup fails covers
	// nobody, and of two that run each other's Hooks the first in the catalogue keeps its own.
	for i := len(todo) - 1; i >= 0; i-- {
		w := todo[i]
		if w.result == resultFailed {
			continue
		}
		if other := s.covering(ctx, sys, hook, w.in, planned, p.removing); other != nil {
			w.result, w.changes = resultOverlap, nil
			w.message = fmt.Sprintf("%s already runs %s's hooks", w.in.AgentName(), other.AgentName())
		}
	}
	return todo, touched
}

// covering returns the Agent whose Hooks in also runs and that has them, or gets them now: then
// in needs no Hook of its own (D8). nil when there is none. An Agent whose Hooks are being
// removed covers nobody.
func (s *Setup) covering(ctx context.Context, sys System, hook HookCommand, in Integration, planned map[string]*work, removing map[string]bool) Integration {
	for _, id := range in.Overlaps(ctx, sys) {
		other := s.find(id)
		if other == nil || other.Unsupported() != "" || id == in.AgentID() || removing[id] {
			continue
		}
		if w, now := planned[id]; now {
			if w.result != resultFailed && w.result != resultOverlap {
				return other
			}
			continue
		}
		switch other.Check(ctx, sys, hook).State {
		case HookAbsent, HookUnsupported, HookBlocked:
		default:
			return other
		}
	}
	return nil
}

// The most Agents that are looked at at the same time (D13).
const atOnce = 8

// detect runs Detect for every Agent, several at a time: a version command that hangs holds up
// only its own Agent.
func detect(ctx context.Context, sys System, ins []Integration) map[string]Detection {
	found := make([]Detection, len(ins))
	each(len(ins), func(i int) { found[i] = ins[i].Detect(ctx, sys) })
	byID := map[string]Detection{}
	for i, in := range ins {
		byID[in.AgentID()] = found[i]
	}
	return byID
}

// each runs do for 0..n-1, atOnce at a time, and waits for all.
func each(n int, do func(i int)) {
	var all sync.WaitGroup
	slots := make(chan struct{}, atOnce)
	for i := range n {
		slots <- struct{}{}
		all.Go(func() {
			defer func() { <-slots }()
			do(i)
		})
	}
	all.Wait()
}

// warnNotOnPath says so when a Hook calls AgentBell by name and no agentbell is on PATH
// (E_NOT_ON_PATH): such a Hook finds nothing to run.
func warnNotOnPath(env cli.Env, sys System, hook HookCommand, todo []*work) {
	if _, err := sys.LookPath(program); err == nil {
		return
	}
	var names []string
	for _, w := range todo {
		if w.line && (w.result == resultInstalled || w.result == resultUpdated || w.result == resultUpToDate) {
			names = append(names, w.in.AgentName())
		}
	}
	if len(names) == 0 {
		return
	}
	fmt.Fprintf(env.Stderr, "agentbell: warning: agentbell is not on PATH, so the hooks of %s can't find it; add %s to PATH (%s)\n",
		strings.Join(names, ", "), filepath.Dir(hook.Exe), codeNotOnPath)
}

// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/astro05/AgentBell/internal/cli"
)

func (s *Setup) uninstallCommand() cli.Command {
	var o options
	return cli.Command{
		Name:    "uninstall",
		Group:   cli.GroupAgents,
		Summary: "Take AgentBell's hooks out of your agents",
		Usage: `Usage: agentbell uninstall [--agents <id,…> | --all] [--purge] [--dry-run] [--yes] [--json]

Removes AgentBell's hooks from the settings of the agents you pick, and nothing
else in those files. Without --agents or --all it shows the agents to pick
from, with those that have the hook ticked. A file that nothing else changed
since setup is as it was before, byte for byte, and its backup is deleted;
otherwise the backup stays and is named. The agentbell program itself is not
removed: the README says how, under "Uninstall".

Flags:
  --agents <id,…>   the agents to take the hooks out of
  --all             every agent that has a hook of AgentBell's
  --purge           also delete AgentBell's own settings, log and cache
  --dry-run         show what would change, and write nothing
  --yes             don't ask before writing; Enter in the list of agents is
                    the answer too
  --json            print one JSON document instead of text
`,
		Flags: func(fs *flag.FlagSet) {
			o.flags(fs)
			fs.BoolVar(&o.purge, "purge", false, "")
		},
		Run: func(ctx context.Context, env cli.Env, args []string) error {
			if len(args) > 0 {
				return cli.ExtraArgument(args[0])
			}
			if err := o.sel.check(); err != nil {
				return err
			}
			sys := s.deps.System(env)
			var picked []Integration
			named := true
			if o.sel.none() {
				if err := jsonNeedsYes(o); err != nil {
					return err
				}
				var err error
				if picked, err = s.pickToUninstall(ctx, env, sys); err != nil {
					return err
				}
				// Enter in the picker was the answer (§3.2), but not to --purge, which it didn't show.
				o.yes = o.yes || !o.purge
			} else {
				var err error
				if picked, named, err = s.pick(o.sel); err != nil {
					return err
				}
			}
			todo, touched := planRemoval(ctx, sys, picked, named)
			out := env.Stdout
			if o.asJSON {
				out = io.Discard // the one JSON document is all that stdout gets
			}
			if len(todo) == 0 {
				fmt.Fprintln(out, "Nothing to remove.")
			}
			also := ""
			if o.purge {
				also = "AgentBell's own settings, log and cache"
			}
			applied, err := s.carryOut(ctx, env, "uninstall", o, todo, touched, also, nil)
			if !applied && !o.dryRun {
				return err // nobody to ask, or the answer was no
			}
			switch {
			case !o.purge || !applied:
			case err != nil:
				// The log tells what went wrong, and the settings are needed to try again.
				fmt.Fprintln(env.Stderr, "agentbell: AgentBell's own settings, log and cache are kept: not every agent's hooks could be removed")
			default:
				err = s.purge(ctx, env, out)
			}
			fmt.Fprintln(out, `To remove the agentbell program itself, see "Uninstall" in the README.`)
			return err
		},
	}
}

// planRemoval works out, for each picked Agent, what uninstall would do. Every file it changes
// holds AgentBell's entries, so none is backed up now.
func planRemoval(ctx context.Context, sys System, picked []Integration, named bool) (todo []*work, touched map[string]bool) {
	touched = map[string]bool{}
	for _, in := range picked {
		w := &work{in: in}
		if in.Unsupported() != "" {
			if named {
				todo = append(todo, unsupported(w))
			}
			continue
		}
		changes, err := in.Remove(ctx, sys)
		switch {
		case err != nil:
			w.failed(err, "")
		case len(changes) == 0 && !named:
			continue // --all is every Agent that has a Hook
		case len(changes) == 0:
			w.result = resultNothing
		default:
			w.result, w.changes = resultRemoved, changes
			for _, c := range changes {
				touched[c.Path] = true
			}
		}
		todo = append(todo, w)
	}
	return todo, touched
}

// The Tray's codes (SPEC-Tray-001), when the purge can't stop it or remove its entry (D26).
const (
	codeTrayStop       = "E_TRAY_STOP"
	codeAutostartWrite = "E_AUTOSTART_WRITE"
)

// purge deletes what AgentBell keeps for itself: its config file, its state and cache folders,
// and the app ID of its Desktop notifications on Windows (§3.3). Never the program. A running
// Tray is stopped and its sign-in entry removed first (D26): a Tray that can't be stopped, or an
// entry that can't be removed, is a problem (exit 3), and the rest of the purge goes on.
func (s *Setup) purge(ctx context.Context, env cli.Env, out io.Writer) error {
	var problems []*cli.Error
	if s.deps.StopTray != nil {
		if err := s.deps.StopTray(ctx, env); err != nil {
			problems = append(problems, &cli.Error{Code: codeTrayStop, Exit: 3, Message: err.Error() + "; run 'agentbell tray --stop'"})
		}
	}
	if s.deps.RemoveAutostart != nil {
		if err := s.deps.RemoveAutostart(env); err != nil {
			problems = append(problems, &cli.Error{Code: codeAutostartWrite, Exit: 3, Message: "the tray still starts at sign-in: " + err.Error()})
		}
	}
	failed := false
	if file := env.Dirs.ConfigFile; file != "" {
		if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
			failed = true
		}
	}
	// The cache first: on Windows it lies inside the state folder.
	for _, dir := range []string{env.Dirs.Cache, env.Dirs.State} {
		if dir == "" {
			continue // an unknown folder is no path (SPEC-001 EC-21)
		}
		if err := os.RemoveAll(dir); err != nil {
			failed = true
		}
	}
	if s.deps.RemoveAppRegistration != nil && s.deps.RemoveAppRegistration() != nil {
		failed = true
	}
	if failed {
		fmt.Fprintln(env.Stderr, "agentbell: warning: some of AgentBell's own files couldn't be deleted")
	} else {
		fmt.Fprintln(out, "Deleted AgentBell's own settings, log and cache.")
	}
	if len(problems) == 0 {
		return nil
	}
	// Each problem has its line; the last is the command's error.
	for _, p := range problems[:len(problems)-1] {
		fmt.Fprintf(env.Stderr, "agentbell: %s (%s)\n", p.Message, p.Code)
	}
	return problems[len(problems)-1]
}

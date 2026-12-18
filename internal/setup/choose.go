// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"maps"

	"github.com/astro05/AgentBell/internal/cli"
)

// seen is what is known of one Agent when the picker opens.
type seen struct {
	in    Integration
	found Detection
	hook  HookState // HookUnsupported for an Agent that can't have a Hook
}

// look runs Detect and Check for every Agent, several at a time (D13), in catalogue order.
func look(ctx context.Context, sys System, hook HookCommand, ins []Integration) []seen {
	all := make([]seen, len(ins))
	each(len(ins), func(i int) {
		in := ins[i]
		all[i] = seen{in: in, found: in.Detect(ctx, sys), hook: HookUnsupported}
		if in.Unsupported() == "" {
			all[i].hook = in.Check(ctx, sys, hook).State
		}
	})
	return all
}

// detections are the Detections of all, by AgentID.
func detections(all []seen) map[string]Detection {
	found := map[string]Detection{}
	for _, a := range all {
		found[a.in.AgentID()] = a.found
	}
	return found
}

// hasHook reports whether an Agent in state has a Hook of AgentBell's that uninstall would take
// out.
func hasHook(state HookState) bool {
	switch state {
	case HookInstalled, HookOutdated, HookStale, HookNeedsTrust, HookPartial:
		return true
	}
	return false
}

// What the pickers say of an Agent's Hook.
var hookWords = map[HookState]string{
	HookAbsent:     "no hook",
	HookInstalled:  "hook installed",
	HookOutdated:   "hook out of date",
	HookStale:      "hook's program gone",
	HookNeedsTrust: "hook not trusted yet",
	HookPartial:    "hook partly installed",
	HookBlocked:    "settings can't be read",
}

// setupItems are the items of setup's picker: an Agent is ticked when it is detected or has the
// Hook (D10).
func setupItems(all []seen) []PickItem {
	items := make([]PickItem, len(all))
	for i, a := range all {
		items[i] = item(a)
		if items[i].Unsupported == "" {
			detected := "not detected"
			if a.found.Installed {
				detected = "detected"
			}
			items[i].About = detected + ", " + hookWords[a.hook]
			items[i].Ticked = a.found.Installed || hasHook(a.hook)
		}
	}
	return items
}

// uninstallItems are the items of uninstall's picker: an Agent is ticked when it has the Hook
// (D10).
func uninstallItems(all []seen) []PickItem {
	items := make([]PickItem, len(all))
	for i, a := range all {
		items[i] = item(a)
		if items[i].Unsupported == "" {
			items[i].About = hookWords[a.hook]
			items[i].Ticked = hasHook(a.hook)
		}
	}
	return items
}

func item(a seen) PickItem {
	return PickItem{ID: a.in.AgentID(), Name: a.in.AgentName(), Unsupported: a.in.Unsupported()}
}

// needsPerson is E_NEEDS_TERMINAL when nobody is there to pick the Agents (D9): checked before
// they are looked at.
func needsPerson(env cli.Env) error {
	if env.Answerable() {
		return nil
	}
	return &cli.Error{Code: codeNeedsTerminal, Exit: exitUsage,
		Message: "there is no terminal to pick the agents on; name them with --agents <id,…> or take all of them with --all"}
}

// choose shows the picker on the terminal: key by key where it can be put in raw mode, else line
// by line.
func choose(ctx context.Context, env cli.Env, title string, items []PickItem) ([]string, error) {
	p := Picker{Title: title, Style: env.ErrStyle()} // the picker draws on stderr
	if width, restore, err := env.RawTerminal(); err == nil {
		defer restore()
		p.Mode, p.Width = PickKeys, width
		return p.Pick(ctx, env.Stdin, env.Stderr, items)
	}
	p.Mode = PickLines
	return p.Pick(ctx, env.Stdin, env.Stderr, items)
}

// pickToSetup shows setup's picker and plans what the choice means (D10): the Hook for each
// Agent that is ticked, and the removal of the Hook of each one that is unticked and has it. A
// ticked Agent that isn't installed is skipped, as with --all (Q4): one that has the Hook keeps it.
func (s *Setup) pickToSetup(ctx context.Context, env cli.Env, sys System, hook HookCommand, includeOverlaps bool) (todo []*work, touched map[string]bool, err error) {
	if err := needsPerson(env); err != nil {
		return nil, nil, err
	}
	all := look(ctx, sys, hook, s.deps.Integrations)
	picked, err := choose(ctx, env, "Agents to set up", setupItems(all))
	if err != nil {
		return nil, nil, err
	}
	ticked := ids(picked)
	var install, remove []Integration
	removing := map[string]bool{}
	for _, a := range all {
		id := a.in.AgentID()
		switch {
		case !ticked[id] && hasHook(a.hook):
			remove = append(remove, a.in)
			removing[id] = true
		case ticked[id]:
			install = append(install, a.in)
		}
	}
	todo, touched = s.planSetup(ctx, sys, hook, install, plan{named: false, includeOverlaps: includeOverlaps, found: detections(all), removing: removing})
	gone, also := planRemoval(ctx, sys, remove, false)
	maps.Copy(touched, also)
	return append(todo, gone...), touched, nil
}

// pickToUninstall shows uninstall's picker and returns the Agents ticked, in catalogue order.
func (s *Setup) pickToUninstall(ctx context.Context, env cli.Env, sys System) ([]Integration, error) {
	if err := needsPerson(env); err != nil {
		return nil, err
	}
	all := look(ctx, sys, s.deps.Hook(env, sys), s.deps.Integrations)
	picked, err := choose(ctx, env, "Agents to take the hooks out of", uninstallItems(all))
	if err != nil {
		return nil, err
	}
	ticked := ids(picked)
	var ins []Integration
	for _, a := range all {
		if ticked[a.in.AgentID()] {
			ins = append(ins, a.in)
		}
	}
	return ins, nil
}

func ids(list []string) map[string]bool {
	set := map[string]bool{}
	for _, id := range list {
		set[id] = true
	}
	return set
}

// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"strings"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/doctor"
)

// DoctorSection returns the Agents section of `agentbell doctor` for the run that env describes:
// each Agent that has a Hook or is installed here, with its Hook's state and file, what is wrong
// with it, and its own notifications that are on (D22). Like status, it writes nothing (INV-07).
func (s *Setup) DoctorSection(env cli.Env) doctor.Section {
	return doctor.Func("Agents", func(ctx context.Context) []doctor.Item {
		sys := s.deps.System(env)
		// The section shows no versions: an Agent's version command, which may take 2 s, would
		// take the whole section's time (SPEC-001 EC-18).
		sys.Version = func(context.Context, []string) string { return "" }
		hook := s.deps.Hook(env, sys)
		_, err := sys.LookPath(program)
		onPath := err == nil
		var items []doctor.Item
		add := func(label, value string, status doctor.ItemStatus, hint string) {
			items = append(items, doctor.Item{Label: label, Value: value, Status: status, Hint: hint})
		}
		if onPath {
			add("agentbell on PATH", "yes", doctor.StatusOK, "")
		} else {
			add("agentbell on PATH", "no", doctor.StatusInfo, "the hooks setup writes call this program by its full path; add its folder to PATH to type agentbell by name")
		}

		agents := s.survey(ctx, sys, hook, onPath)
		shown := 0
		for i, a := range agents {
			if ctx.Err() != nil {
				return items
			}
			if !a.Installed && (a.Hook == HookAbsent || a.Hook == HookUnsupported) {
				continue
			}
			shown++
			value, status, hint := hookItem(a)
			add(a.Name, value, status, hint)
			for _, note := range a.Notes {
				add(a.Name, note, doctor.StatusInfo, "")
			}
			if a.Hook == HookAbsent || a.Hook == HookUnsupported {
				continue
			}
			if own := s.deps.Integrations[i].OwnNotifications(ctx, sys); len(own) > 0 {
				add(a.Name, "its own notifications are on ("+strings.Join(own, ", ")+"): you may hear two sounds", doctor.StatusInfo,
					"turn them off in "+a.Name+" to hear AgentBell's alone")
			}
		}
		if shown == 0 {
			add("Agents", "none installed here, and no hooks", doctor.StatusInfo, wrapperHint)
		}
		return items
	})
}

// hookItem is the item of one Agent's Hook.
func hookItem(a agentStatusDoc) (value string, status doctor.ItemStatus, hint string) {
	switch {
	case !a.Supported:
		return "installed; it can't have a hook: " + a.Reason, doctor.StatusInfo, "Instead, " + wrapperHint
	case a.Hook == HookAbsent:
		return "installed, no hook", doctor.StatusInfo, "agentbell setup --agents " + a.ID
	}
	value = "hook " + string(a.Hook)
	if len(a.Files) > 0 {
		value += " in " + strings.Join(a.Files, ", ")
	}
	if a.Problem != "" {
		words, known := problemWords[a.Problem]
		if !known {
			words = "there is a problem with its hook"
		}
		return value + " (" + a.Problem + ")", doctor.StatusProblem, words
	}
	if a.Hook != HookInstalled {
		return value, doctor.StatusWarn, "agentbell setup --agents " + a.ID
	}
	return value, doctor.StatusOK, ""
}

// SPDX-License-Identifier: MIT

package tray

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

// agentsEvery is how old Settings › Agents may be when the menu opens before it is read again
// (D17).
const agentsEvery = 30 * time.Second

// agentRow is one Agent as Settings › Agents lists it (D17).
type agentRow struct {
	ID, Name string
	Hook     string // installed, partial, outdated or absent, as `status` says
	Problem  string // what `status` found wrong with its files; "" when nothing
}

// connected reports whether the Agent's Hook is in place.
func (a agentRow) connected() bool { return a.Hook == "installed" }

// statusDoc is the part of `agentbell status --json` the Tray reads (SPEC-Setup-001).
type statusDoc struct {
	Agents []struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Supported bool   `json:"supported"`
		Installed bool   `json:"installed"`
		Hook      string `json:"hook"`
		Problem   string `json:"problem"`
	} `json:"agents"`
}

// parseAgents is the Agents Settings › Agents lists, from `status --json`: those that can have
// a Hook and are installed or have one (D17), in the order `status` gives.
func parseAgents(out []byte) ([]agentRow, error) {
	var doc statusDoc
	if err := json.Unmarshal(out, &doc); err != nil {
		return nil, errors.New("agentbell status gave no report")
	}
	var rows []agentRow
	for _, a := range doc.Agents {
		if a.Supported && (a.Installed || a.Hook != "absent") {
			rows = append(rows, agentRow{ID: a.ID, Name: a.Name, Hook: a.Hook, Problem: a.Problem})
		}
	}
	return rows, nil
}

// setupDoc is the part of `agentbell setup --json` the Tray reads.
type setupDoc struct {
	Agents []struct {
		ID     string   `json:"id"`
		Result string   `json:"result"`
		Notes  []string `json:"notes"`
	} `json:"agents"`
}

// refreshAgents reads the Agents' status again in the background when force, or when what the
// menu shows is older than agentsEvery; the menu follows once it is read.
func (s *state) refreshAgents(force bool) {
	s.mu.Lock()
	if s.agentsBusy || !force && s.agentsKnown && s.env.Now().Sub(s.agentsAt) < agentsEvery {
		s.mu.Unlock()
		return
	}
	s.agentsBusy = true
	s.mu.Unlock()
	go func() {
		rows, err := s.readAgents()
		s.mu.Lock()
		s.agentsBusy = false
		s.agentsAt = s.env.Now()
		if err == nil {
			s.agents, s.agentsKnown = rows, true
		}
		s.mu.Unlock()
		s.redraw()
	}()
}

// readAgents runs `agentbell status --json`.
func (s *state) readAgents() ([]agentRow, error) {
	exe, err := s.t.deps.Exe()
	if err != nil {
		return nil, err
	}
	out, err := s.t.deps.Run(s.ctx, []string{exe, "status", "--json"})
	if len(out) == 0 && err != nil {
		return nil, err
	}
	return parseAgents(out)
}

// connect sets up the Agents ids with `agentbell setup --agents <ids> --yes --json` (D17) and
// says how it went in the menu header: what was connected, what to restart, or what failed.
func (s *state) connect(ids []string) {
	if len(ids) == 0 {
		return
	}
	exe, err := s.t.deps.Exe()
	if err != nil {
		s.setError(err.Error())
		return
	}
	s.setNote("Connecting…")
	s.redraw()
	out, err := s.t.deps.Run(s.ctx, []string{exe, "setup", "--agents", strings.Join(ids, ","), "--yes", "--json"})
	var doc setupDoc
	if jerr := json.Unmarshal(out, &doc); jerr != nil || len(doc.Agents) == 0 {
		if err == nil {
			err = errors.New("agentbell setup gave no report")
		}
		s.setError(err.Error())
		s.refreshAgents(true)
		return
	}
	var done, failed, notes []string
	for _, a := range doc.Agents {
		name := s.agentName(a.ID)
		switch a.Result {
		case "installed", "updated", "up-to-date":
			done = append(done, name)
		default:
			failed = append(failed, name)
		}
		for _, n := range a.Notes {
			if !slices.Contains(notes, n) {
				notes = append(notes, n)
			}
		}
	}
	switch {
	case len(failed) > 0:
		s.setError("Couldn't connect " + strings.Join(failed, ", ") + ": see Run doctor")
	case len(notes) > 0:
		s.setNote("Connected " + strings.Join(done, ", ") + ". " + strings.Join(notes, ". "))
	default:
		s.setNote("Connected " + strings.Join(done, ", "))
	}
	s.refreshAgents(true)
}

// agentName is an Agent's name as last listed; its id when it isn't.
func (s *state) agentName(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.agents {
		if a.ID == id {
			return a.Name
		}
	}
	return id
}

// redraw polls and shows the look again.
func (s *state) redraw() {
	s.poll()
	if s.host != nil {
		s.host.Show(s.look())
	}
}

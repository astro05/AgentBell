// SPDX-License-Identifier: MIT

package setup

import (
	"encoding/json"
	"fmt"

	"github.com/astro05/AgentBell/internal/cli"
)

// report prints what setup or uninstall is about to do and what it did. It prints summaries of
// AgentBell's own entries and the names of files, never what a file holds (D11, INV-09).
type report struct {
	env    cli.Env
	cmd    string
	asJSON bool
	dryRun bool
}

// summary lists, before anything is written, each file that would change and how. also is one
// more thing the command would delete.
func (r report) summary(todo []*work, also string) {
	if r.asJSON {
		return
	}
	out := r.env.Stdout
	if r.dryRun {
		fmt.Fprintln(out, "Dry run: nothing is written.")
	}
	for _, w := range todo {
		if len(w.changes) == 0 {
			continue
		}
		fmt.Fprintln(out, w.in.AgentName())
		for i, c := range w.changes {
			fmt.Fprintln(out, "  "+c.Path)
			for _, line := range c.Summary {
				fmt.Fprintln(out, "    "+line)
			}
			// Setup names the backup it makes or has. What becomes of it on uninstall is known
			// once the file is written, and is said then.
			if r.cmd == "setup" && i < len(w.results) && w.results[i].Backup != "" {
				fmt.Fprintln(out, "    backup: "+w.results[i].Backup)
			}
		}
	}
	if also != "" {
		fmt.Fprintln(out, "Also to delete: "+also)
	}
}

// The words of a result in the text output.
var resultWords = map[string]string{
	resultInstalled: "installed",
	resultUpdated:   "updated",
	resultUpToDate:  "up to date",
	resultRemoved:   "removed",
	resultNothing:   "nothing to remove",
}

// results prints what became of each Agent: one line each, a failure on stderr, and after it
// the Agent's notes and the backups that were kept.
func (r report) results(todo []*work) {
	if r.asJSON {
		r.json(todo)
	}
	for _, w := range todo {
		switch {
		case w.result == resultFailed:
			fmt.Fprintf(r.env.Stderr, "agentbell: %s (%s)\n", w.message, w.code)
			continue
		case r.asJSON:
			continue
		case w.result == resultOverlap:
			fmt.Fprintf(r.env.Stdout, "%s: skipped: %s; --include-overlaps adds its own hook too\n", w.in.AgentName(), w.message)
		default:
			fmt.Fprintf(r.env.Stdout, "%s: %s\n", w.in.AgentName(), resultWords[w.result])
		}
		for _, note := range w.notes {
			fmt.Fprintln(r.env.Stdout, "  note: "+note)
		}
		if r.cmd == "uninstall" && !r.dryRun {
			for _, res := range w.results {
				if res.Backup != "" {
					fmt.Fprintln(r.env.Stdout, "  "+backupKeptPrefix+res.Backup+" (the file changed since setup)")
				}
			}
		}
	}
}

// The JSON document of setup and uninstall (§3.1).
type (
	changesDoc struct {
		SchemaVersion int        `json:"schemaVersion"`
		DryRun        bool       `json:"dryRun"`
		Agents        []agentDoc `json:"agents"`
	}
	agentDoc struct {
		ID      string      `json:"id"`
		Result  string      `json:"result"`
		Code    string      `json:"code"`
		Changes []changeDoc `json:"changes"`
		Notes   []string    `json:"notes"`
	}
	changeDoc struct {
		File    string   `json:"file"`
		Summary []string `json:"summary"`
		Backup  string   `json:"backup"`
	}
)

func (r report) json(todo []*work) {
	doc := changesDoc{SchemaVersion: 1, DryRun: r.dryRun, Agents: []agentDoc{}}
	for _, w := range todo {
		a := agentDoc{ID: w.in.AgentID(), Result: w.result, Code: w.code, Changes: []changeDoc{}, Notes: orNone(w.notes)}
		for i, c := range w.changes {
			change := changeDoc{File: c.Path, Summary: orNone(c.Summary)}
			if i < len(w.results) {
				change.Backup = w.results[i].Backup
			}
			a.Changes = append(a.Changes, change)
		}
		doc.Agents = append(doc.Agents, a)
	}
	writeJSON(r.env, doc)
}

// writeJSON prints doc as the one JSON document of a command's stdout.
func writeJSON(env cli.Env, doc any) {
	enc := json.NewEncoder(env.Stdout)
	enc.SetEscapeHTML(false) // paths and summaries are shown as they are
	enc.SetIndent("", "  ")
	_ = enc.Encode(doc) // a failed write means stdout was closed: not an error (SPEC-001 EC-17)
}

// orNone is list, or an empty list for none: JSON readers get [] and never null.
func orNone(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

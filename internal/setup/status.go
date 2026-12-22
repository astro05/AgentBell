// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/cli/ui"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

func (s *Setup) statusCommand() cli.Command {
	var asJSON bool
	return cli.Command{
		Name:    "status",
		Group:   cli.GroupAgents,
		Summary: "Show your agents and their hooks",
		Usage: `Usage: agentbell status [--json]

Lists every agent AgentBell knows: whether it is installed here, whether it has
AgentBell's hooks and in which state, and the file they are in. For an agent
that can't have a hook it says why. It changes nothing.

Flags:
  --json   print one JSON document instead of text
`,
		Flags: func(fs *flag.FlagSet) { fs.BoolVar(&asJSON, "json", false, "") },
		Run: func(ctx context.Context, env cli.Env, args []string) error {
			if len(args) > 0 {
				return cli.ExtraArgument(args[0])
			}
			sys := s.deps.System(env)
			hook := s.deps.Hook(env, sys)
			_, err := sys.LookPath(program)
			doc := statusDoc{
				SchemaVersion: 1,
				AgentBell:     programDoc{Version: version(env), Executable: hook.Exe, OnPath: err == nil},
				Agents:        s.survey(ctx, sys, hook, err == nil),
			}
			for _, a := range doc.Agents {
				if a.Problem != "" {
					doc.Problems++
				}
			}
			if asJSON {
				writeJSON(env, doc)
				return nil
			}
			printStatus(env, doc)
			return nil
		},
	}
}

// The JSON document of status (§3.1).
type (
	statusDoc struct {
		SchemaVersion int              `json:"schemaVersion"`
		AgentBell     programDoc       `json:"agentbell"`
		Agents        []agentStatusDoc `json:"agents"`
		Problems      int              `json:"problems"`
	}
	programDoc struct {
		Version    string `json:"version"`
		Executable string `json:"executable"`
		OnPath     bool   `json:"onPath"`
	}
	agentStatusDoc struct {
		ID              string                    `json:"id"`
		Name            string                    `json:"name"`
		Tier            Tier                      `json:"tier"`
		Supported       bool                      `json:"supported"`
		Reason          string                    `json:"reason"`
		Installed       bool                      `json:"installed"`
		Version         string                    `json:"version"`
		Evidence        string                    `json:"evidence"`
		Hook            HookState                 `json:"hook"`
		Events          map[alert.Event]HookState `json:"events"`
		Files           []string                  `json:"files"`
		AlsoRunsHooksOf []string                  `json:"alsoRunsHooksOf"`
		Notes           []string                  `json:"notes"`
		Problem         string                    `json:"problem"`
		Forms           []Form                    `json:"forms"`
	}
)

// survey looks at every Agent of the catalogue, several at a time (D13), and returns them in
// catalogue order.
func (s *Setup) survey(ctx context.Context, sys System, hook HookCommand, onPath bool) []agentStatusDoc {
	agents := make([]agentStatusDoc, len(s.deps.Integrations))
	each(len(agents), func(i int) {
		in := s.deps.Integrations[i]
		found := in.Detect(ctx, sys)
		a := agentStatusDoc{
			ID: in.AgentID(), Name: in.AgentName(), Tier: in.Tier(),
			Supported: in.Unsupported() == "", Reason: in.Unsupported(),
			Installed: found.Installed, Version: found.Version, Evidence: found.Evidence,
			Hook: HookUnsupported, Events: map[alert.Event]HookState{},
			Files: []string{}, AlsoRunsHooksOf: []string{}, Notes: []string{}, Forms: []Form{},
		}
		if lister, ok := in.(FormLister); ok {
			a.Forms = append(a.Forms, lister.Forms()...)
		}
		if a.Supported {
			cmd := hook.recording()
			st := in.Check(ctx, sys, cmd)
			a.Hook, a.Problem = st.State, st.Problem
			a.Files, a.Notes = orNone(st.Files), orNone(st.Notes)
			if st.Events != nil {
				a.Events = st.Events
			}
			a.AlsoRunsHooksOf = orNone(in.Overlaps(ctx, sys))
			switch {
			case a.Problem != "":
			case a.Hook == HookStale:
				a.Problem = codeStale
			case a.Hook == HookBlocked:
				a.Problem = edit.CodeParse // a file that can't be read is what blocks a Hook
			case a.Hook != HookAbsent && cmd.used.line && !onPath:
				// A Hook that calls agentbell by name, and no agentbell on PATH for it to find.
				a.Problem = codeNotOnPath
			}
		}
		agents[i] = a
	})
	return agents
}

// codeStale is the problem of a Hook whose program is gone, where its Integration names none.
const codeStale = "E_HOOK_STALE"

// version is this program's version as `agentbell version` prints it.
func version(env cli.Env) string {
	if env.Build.Version == "" {
		return "dev"
	}
	return env.Build.Version
}

// printStatus writes status's text (§3.2 "Status text", D23): AgentBell itself, the table of every
// Agent, what to do next, and why some Agents can't have a Hook.
func printStatus(env cli.Env, doc statusDoc) {
	out, st := env.Stdout, env.Style()
	onPath := st.Mark(ui.MarkProblem) + " no"
	if doc.AgentBell.OnPath {
		onPath = st.Mark(ui.MarkOK) + " yes"
	}
	const label = "  On PATH   " // the labels are as wide as this one
	program := hanging(st, doc.AgentBell.Executable, len(label))
	fmt.Fprintf(out, "%s\n  Program   %s\n%s%s\n\n", st.Bold("AgentBell "+doc.AgentBell.Version), program, label, onPath)

	table := ui.Table{Head: []string{"Agent", "Installed", "Hook", "Settings file"}}
	for _, a := range doc.Agents {
		installed := st.Mark(ui.MarkNone) + " no"
		switch {
		case a.Installed && a.Version != "":
			installed = st.Mark(ui.MarkOK) + " " + a.Version
		case a.Installed:
			installed = st.Mark(ui.MarkOK) + " yes"
		}
		where := strings.Join(a.Files, "\n")
		if !a.Supported {
			where = "no hooks: see the notes below"
		}
		table.Rows = append(table.Rows, []string{a.Name, installed, st.Mark(hookMark(a)) + " " + string(a.Hook), where})
	}
	_ = st.WriteTable(out, table) // a failed write means stdout was closed: not an error (SPEC-001 EC-17)

	fmt.Fprintf(out, "\n%s\n", st.Heading("Next steps"))
	writeSteps(out, st, nextSteps(doc.Agents))

	var unsupported []agentStatusDoc
	for _, a := range doc.Agents {
		if !a.Supported {
			unsupported = append(unsupported, a)
		}
	}
	if len(unsupported) > 0 {
		fmt.Fprintf(out, "\n%s\n", st.Heading("Notes"))
		var names []string
		for _, a := range unsupported {
			names = append(names, a.Name)
		}
		width := widest(names)
		for _, a := range unsupported {
			fmt.Fprintf(out, "  %s %s  %s\n", st.Mark(ui.MarkNotPossible), pad(a.Name, width), hanging(st, a.Reason, textColumn(width)))
		}
		fmt.Fprintf(out, "  Instead, %s.\n", wrapperHint)
	}
	printForms(env, doc)
}

// printForms writes the Apps and IDEs section (D30): the Forms of each installed Agent, as its
// vendor documents them.
func printForms(env cli.Env, doc statusDoc) {
	out, st := env.Stdout, env.Style()
	var names []string
	for _, a := range doc.Agents {
		if a.Installed && len(a.Forms) > 0 {
			names = append(names, a.Name)
		}
	}
	if len(names) == 0 {
		return
	}
	fmt.Fprintf(out, "\n%s\n  What each vendor documents; docs/acceptance/apps.md in the repository says what was run.\n", st.Heading("Apps and IDEs"))
	width := widest(names)
	for _, a := range doc.Agents {
		if !a.Installed {
			continue
		}
		for _, f := range a.Forms {
			mark, text := ui.MarkOK, f.Name
			switch f.Hooks {
			case FormUnconfirmed:
				mark, text = ui.MarkNone, text+": not confirmed"
			case FormNone:
				mark, text = ui.MarkNotPossible, text+": not heard"
			}
			if f.Note != "" {
				text += ": " + f.Note
			}
			fmt.Fprintf(out, "  %s %s  %s\n", st.Mark(mark), pad(a.Name, width), hanging(st, text, textColumn(width)))
		}
	}
}

// hookMark is the Mark of a's Hook state (D23): a mark follows the state, not the command.
func hookMark(a agentStatusDoc) ui.Mark {
	switch a.Hook {
	case HookInstalled:
		return ui.MarkOK
	case HookOutdated, HookNeedsTrust, HookPartial:
		return ui.MarkWarn
	case HookStale, HookBlocked:
		return ui.MarkProblem
	case HookAbsent:
		if a.Installed {
			return ui.MarkProblem // installed, so it should alert, and it can't
		}
		return ui.MarkNone
	}
	return ui.MarkNotPossible
}

// step is one line of Next steps: what needs the user, and the command that fixes it, if any.
type step struct {
	mark ui.Mark
	name string
	text string
	fix  string // the command that fixes it; "" when there is none
}

// nextSteps is what status asks of the user, Agent by Agent in registration order: each note,
// the problem, and a Hook to set up or bring up to date.
func nextSteps(agents []agentStatusDoc) []step {
	var steps []step
	for _, a := range agents {
		// An Integration's notes ask the user to act (restart the Agent, trust the Hook): warnings.
		for _, note := range a.Notes {
			steps = append(steps, step{mark: ui.MarkWarn, name: a.Name, text: note})
		}
		if a.Problem != "" {
			words, known := problemWords[a.Problem]
			if !known {
				words = "there is a problem with its hook"
			}
			steps = append(steps, step{mark: ui.MarkProblem, name: a.Name, text: words + " (" + a.Problem + ")"})
		}
		fix := "agentbell setup --agents " + a.ID
		switch {
		case a.Hook == HookOutdated:
			steps = append(steps, step{mark: ui.MarkWarn, name: a.Name, text: "the hook is outdated", fix: fix})
		case a.Hook == HookPartial:
			steps = append(steps, step{mark: ui.MarkWarn, name: a.Name, text: "some events have no hook", fix: fix})
		case a.Hook == HookAbsent && a.Installed && a.Supported:
			steps = append(steps, step{mark: ui.MarkProblem, name: a.Name, text: "installed, no hook", fix: fix})
		}
	}
	return steps
}

// writeSteps writes steps with the Agents' names padded to one width, each text wrapped to the
// terminal under itself and its fix under it; with none, the line that says every installed Agent
// will alert.
func writeSteps(out io.Writer, st ui.Style, steps []step) {
	if len(steps) == 0 {
		fmt.Fprintf(out, "  %s Every installed agent will alert you.\n", st.Mark(ui.MarkOK))
		return
	}
	var names []string
	for _, s := range steps {
		names = append(names, s.name)
	}
	width := widest(names)
	column := textColumn(width)
	for _, s := range steps {
		fmt.Fprintf(out, "  %s %s  %s\n", st.Mark(s.mark), pad(s.name, width), hanging(st, s.text, column))
		if s.fix != "" {
			// The fix's mark and space take two columns of the line.
			fmt.Fprintf(out, "%s%s %s\n", strings.Repeat(" ", column), st.Mark(ui.MarkFix), hanging(st, s.fix, column+2))
		}
	}
}

// textColumn is where the text of a line of Next steps or Notes starts: after two spaces, the mark
// and a space, a name padded to width, and two spaces.
func textColumn(width int) int { return 2 + 2 + width + 2 }

// hanging is text wrapped to what is left of the terminal after column, each further line indented
// to column, so it reads on under its first. Not a terminal: text as it is.
func hanging(st ui.Style, text string, column int) string {
	if st.Width < 1 {
		return text
	}
	return strings.ReplaceAll(ui.Wrap(text, max(st.Width-column, 1)), "\n", "\n"+strings.Repeat(" ", column))
}

// widest is the width of the widest of names.
func widest(names []string) int {
	width := 0
	for _, name := range names {
		width = max(width, ui.Cells(name))
	}
	return width
}

// pad is text followed by spaces up to width columns.
func pad(text string, width int) string {
	return text + strings.Repeat(" ", max(width-ui.Cells(text), 0))
}

// What a problem means, for the person who reads status.
var problemWords = map[string]string{
	codeStale:      "the hook's program is gone; run 'agentbell setup' again",
	codeNotOnPath:  "the hook calls agentbell, which is not on PATH; add its folder to PATH",
	edit.CodeParse: "the file can't be read; fix it or remove it",
}

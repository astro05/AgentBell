// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"flag"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

func (s *Setup) statusCommand() cli.Command {
	var asJSON bool
	return cli.Command{
		Name:    "status",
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
			Files: []string{}, AlsoRunsHooksOf: []string{}, Notes: []string{},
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

func printStatus(env cli.Env, doc statusDoc) {
	out := env.Stdout
	onPath := "yes"
	if !doc.AgentBell.OnPath {
		onPath = "no"
	}
	fmt.Fprintf(out, "AgentBell %s\n  program: %s\n  on PATH: %s\n\n", doc.AgentBell.Version, doc.AgentBell.Executable, onPath)

	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "AGENT\tINSTALLED\tHOOK\tFILE")
	for _, a := range doc.Agents {
		installed := "no"
		switch {
		case a.Installed && a.Version != "":
			installed = "yes (" + a.Version + ")"
		case a.Installed:
			installed = "yes"
		}
		where := strings.Join(a.Files, ", ")
		if !a.Supported {
			where = a.Reason + " Instead, " + wrapperHint + "."
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", a.Name, installed, a.Hook, where)
	}
	_ = table.Flush() // a failed write means stdout was closed: not an error (SPEC-001 EC-17)

	for _, a := range doc.Agents {
		for _, note := range a.Notes {
			fmt.Fprintf(out, "\n%s: %s", a.Name, note)
		}
		if words, known := problemWords[a.Problem]; known {
			fmt.Fprintf(out, "\n%s: %s (%s)", a.Name, words, a.Problem)
		} else if a.Problem != "" {
			fmt.Fprintf(out, "\n%s: there is a problem with its hook (%s)", a.Name, a.Problem)
		}
		if len(a.Notes) > 0 || a.Problem != "" {
			fmt.Fprintln(out)
		}
	}
}

// What a problem means, for the person who reads status.
var problemWords = map[string]string{
	codeStale:      "the hook's program is gone; run 'agentbell setup' again",
	codeNotOnPath:  "the hook calls agentbell, which is not on PATH; add its folder to PATH",
	edit.CodeParse: "the file can't be read; fix it or remove it",
}

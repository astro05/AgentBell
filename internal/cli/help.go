// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/astro05/AgentBell/internal/cli/ui"
)

// helpCommand lists the commands, or shows one command's usage.
func helpCommand() Command {
	return Command{
		Name:    "help",
		Group:   GroupUpkeep,
		Summary: "Show help for AgentBell or for one command",
		Usage: `Usage: agentbell help [<command>]

Without a command, lists AgentBell's commands. With one, shows that command's
usage, flags and examples. 'agentbell <command> --help' is the same.
`,
		Run: func(_ context.Context, env Env, args []string) error {
			switch len(args) {
			case 0:
				writeShortHelp(env.Stdout, env.commands, env.Style())
				return nil
			case 1:
				c, ok := find(env.commands, args[0])
				if !ok || c.Hidden { // an internal command has no help: for the user it doesn't exist
					return unknownCommand(args[0], env.commands)
				}
				writeUsage(env.Stdout, c.Usage, env.Style())
				return nil
			}
			return ExtraArgument(args[1])
		},
	}
}

// groups are the help groups, in the order help lists them (REQ-002). A command of another group,
// or of none, comes last, under no heading.
var groups = []string{GroupAlerts, GroupAgents, GroupUpkeep}

// The help groups of the commands (SPEC-001 §3.1 Command.Group).
const (
	GroupAlerts = "Alerts"
	GroupAgents = "Agents"
	GroupUpkeep = "Help and upkeep"
)

// writeShortHelp lists the commands that aren't Hidden under their groups' headings: bold
// headings and cyan names on a terminal with colour (SPEC-001 §3.2 Short help).
func writeShortHelp(w io.Writer, commands []Command, st ui.Style) {
	commands = slices.DeleteFunc(slices.Clone(commands), func(c Command) bool { return c.Hidden })
	width := 0
	for _, c := range commands {
		width = max(width, ui.Cells(c.Name))
	}
	var b strings.Builder
	b.WriteString(st.Bold("AgentBell") + " · an alert when your AI coding agent is done, waiting for you, or stops on an error\n\n")
	b.WriteString(st.Bold("Usage:") + " agentbell <command> [flags] [arguments]\n")
	groupOf := func(c Command) string {
		if slices.Contains(groups, c.Group) {
			return c.Group
		}
		return ""
	}
	for _, group := range slices.Concat(groups, []string{""}) {
		heading := true
		for _, c := range commands {
			if groupOf(c) != group {
				continue
			}
			if heading {
				b.WriteString("\n")
				if group != "" {
					b.WriteString(st.Heading(group) + "\n")
				}
				heading = false
			}
			// The name is painted in the colour of a command to run (MarkFix), then padded.
			name := st.Paint(ui.MarkFix, c.Name) + strings.Repeat(" ", width-ui.Cells(c.Name))
			fmt.Fprintf(&b, "  %s  %s\n", name, c.Summary)
		}
	}
	b.WriteString("\nRun 'agentbell help <command>' for a command's flags and examples.\n")
	_, _ = io.WriteString(w, b.String())
}

// usageSections are the words that start the sections of a command's Usage.
var usageSections = []string{"Usage:", "Flags:", "Keys:", "Examples:", "Exit codes:"}

// writeUsage writes a command's Usage, the word that starts each section bold on a terminal with
// colour (SPEC-001 §3.2 Command help).
func writeUsage(w io.Writer, usage string, st ui.Style) {
	lines := strings.SplitAfter(usage, "\n")
	for i, line := range lines {
		for _, word := range usageSections {
			if rest, ok := strings.CutPrefix(line, word); ok {
				lines[i] = st.Bold(word) + rest
				break
			}
		}
	}
	_, _ = io.WriteString(w, strings.Join(lines, ""))
}

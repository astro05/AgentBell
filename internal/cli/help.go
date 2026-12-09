// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
)

// helpCommand lists the commands, or shows one command's usage.
func helpCommand() Command {
	return Command{
		Name:    "help",
		Summary: "Show help for AgentBell or for one command",
		Usage: `Usage: agentbell help [<command>]

Without a command, lists AgentBell's commands. With one, shows that command's
usage, flags and examples. 'agentbell <command> --help' is the same.
`,
		Run: func(_ context.Context, env Env, args []string) error {
			switch len(args) {
			case 0:
				writeShortHelp(env.Stdout, env.commands)
				return nil
			case 1:
				c, ok := find(env.commands, args[0])
				if !ok || c.Hidden { // an internal command has no help: for the user it doesn't exist
					return unknownCommand(args[0], env.commands)
				}
				_, _ = io.WriteString(env.Stdout, c.Usage)
				return nil
			}
			return ExtraArgument(args[1])
		},
	}
}

func writeShortHelp(w io.Writer, commands []Command) {
	commands = slices.DeleteFunc(slices.Clone(commands), func(c Command) bool { return c.Hidden })
	width := 0
	for _, c := range commands {
		width = max(width, len(c.Name))
	}
	var b strings.Builder
	b.WriteString("Usage: agentbell <command> [flags] [arguments]\n\n")
	b.WriteString("AgentBell gives an alert when an AI coding agent finishes, needs you, or stops on an error.\n\n")
	b.WriteString("Commands:\n")
	for _, c := range commands {
		fmt.Fprintf(&b, "  %-*s  %s\n", width, c.Name, c.Summary)
	}
	b.WriteString("\nRun 'agentbell help <command>' for a command's flags and examples.\n")
	_, _ = io.WriteString(w, b.String())
}

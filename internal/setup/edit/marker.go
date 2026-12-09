// SPDX-License-Identifier: MIT

package edit

import (
	"slices"
	"strings"
)

// The Marker of a Hook that is a command (SPEC-Setup-001 D7 a): the program is agentbell, in any
// folder, and it is told to notify for one Agent.
const (
	hookCommand = "notify"
	hookAgent   = "--agent"
)

// IsHookLine reports whether cmd, a shell command line, is AgentBell's Hook of the Agent agentID:
// `agentbell notify … --agent <id> …`, with the program in any folder, quoted or not, and
// possibly after PowerShell's call operator (&). A line that does more than that (two commands
// joined, a pipe, a redirection) is the user's own, and never AgentBell's to change or remove.
func IsHookLine(cmd, agentID string) bool {
	cmd = strings.TrimSpace(cmd)
	if rest, ok := strings.CutPrefix(cmd, "&"); ok {
		cmd = strings.TrimSpace(rest)
	}
	var program, rest string
	switch {
	case cmd == "":
		return false
	case cmd[0] == '"' || cmd[0] == '\'':
		closing := strings.IndexByte(cmd[1:], cmd[0])
		if closing < 0 {
			return false
		}
		program, rest = cmd[1:1+closing], cmd[closing+2:]
		if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
			return false // "…"more is another word
		}
	default:
		end := strings.IndexAny(cmd, " \t")
		if end < 0 {
			end = len(cmd)
		}
		program, rest = cmd[:end], cmd[end:]
	}
	if strings.ContainsAny(rest, ";|&<>`\n") {
		return false // more than one command: not AgentBell's line
	}
	return IsHookArgv(append([]string{program}, strings.Fields(rest)...), agentID)
}

// IsHookArgv reports whether argv, a program and its arguments, is AgentBell's Hook of the Agent
// agentID.
func IsHookArgv(argv []string, agentID string) bool {
	if len(argv) < 2 || !isAgentBell(argv[0]) || argv[1] != hookCommand {
		return false
	}
	args := argv[2:]
	if at := slices.Index(args, hookAgent); at >= 0 && at+1 < len(args) {
		return args[at+1] == agentID
	}
	return slices.Contains(args, hookAgent+"="+agentID)
}

// isAgentBell reports whether program is AgentBell's executable: its name, without the folders.
func isAgentBell(program string) bool {
	name := program[strings.LastIndexAny(program, `/\`)+1:]
	return name == "agentbell" || strings.EqualFold(name, "agentbell.exe")
}

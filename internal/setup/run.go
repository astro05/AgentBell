// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
)

// The Wrapper's code and exit codes (SPEC-Setup-001 §4.2, INV-10).
const (
	codeRunStart    = "E_RUN_START"
	exitCantStart   = 127
	exitInterrupted = 130
)

// agentID is the form of an Agent ID (SPEC-Integrations-001 §3.1).
var agentID = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func (s *Setup) runCommand() cli.Command {
	var agent string
	return cli.Command{
		Name:    "run",
		Group:   cli.GroupAlerts,
		Summary: "Run a command and alert when it ends",
		Usage: `Usage: agentbell run [--agent <id>] -- <command> [args...]

Runs the command in this terminal, with its input and output as they are, and
gives an Alert when it ends: done when it exits 0, error otherwise. Nothing is
alerted when you stop it with Ctrl+C. It exits with the command's exit code;
127 when the command can't be started, 130 after Ctrl+C.

For agents without hooks: agentbell run -- aider

Flags:
  --agent <id>   the agent the Alert names, for the sound and the mute setting
                 (default: the command's name, e.g. my-tool for "My Tool.exe")
`,
		Flags:       func(fs *flag.FlagSet) { fs.StringVar(&agent, "agent", "", "") },
		Passthrough: true,
		Run: func(ctx context.Context, env cli.Env, args []string) error {
			return s.run(ctx, env, agent, args)
		},
	}
}

// run is the Wrapper (D12): the command runs with this terminal's streams; AgentBell's own
// Ctrl+C handling (cmd/agentbell) keeps it alive until the command has ended.
func (s *Setup) run(ctx context.Context, env cli.Env, agent string, args []string) error {
	if len(args) == 0 {
		return cli.UsageError("run needs a command: agentbell run -- <command> [args...]")
	}
	if agent == "" {
		agent = wrappedAgent(args[0], runtime.GOOS)
	} else if !agentID.MatchString(agent) {
		return cli.UsageError(fmt.Sprintf("--agent %q isn't an agent ID: lower-case letters, digits and hyphens", agent))
	}
	cmd := exec.Command(args[0], args[1:]...) // never ended by ctx: the user ends it, or it ends
	cmd.Stdin, cmd.Stdout, cmd.Stderr = env.Stdin, env.Stdout, env.Stderr
	if err := cmd.Start(); err != nil {
		return &cli.Error{Code: codeRunStart, Exit: exitCantStart, Message: fmt.Sprintf("can't start %s: %s", args[0], startProblem(args[0], err))}
	}
	_ = cmd.Wait() // the exit is read from the process state; a copy error of a stream adds nothing
	code, interrupted := platform.ExitOf(cmd.ProcessState)
	switch {
	case interrupted:
		return cli.ExitCode(exitInterrupted)
	case ctx.Err() != nil:
		// Ctrl+C while it ran, and the command carried on to its own end: the user is here.
		return exitWith(code)
	}
	event := alert.EventDone
	if code != 0 {
		event = alert.EventError
	}
	s.deps.Dispatch(ctx, env, alert.Request{Agent: agent, Event: event, Session: fmt.Sprintf("run-%d", os.Getpid())})
	return exitWith(code)
}

// exitWith is the result of a command that ended with code.
func exitWith(code int) error {
	if code == 0 {
		return nil
	}
	return cli.ExitCode(code)
}

// startProblem says in a few words why command couldn't start.
func startProblem(command string, err error) string {
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return "not found on PATH"
	case errors.Is(err, exec.ErrDot):
		return "it is only in the current folder; give its path: ." + string(filepath.Separator) + command
	case errors.Is(err, fs.ErrNotExist):
		return "no such file"
	case errors.Is(err, fs.ErrPermission):
		return "not executable"
	}
	return err.Error()
}

// programExtensions are the extensions of a program's file on Windows, which an Agent name drops.
var programExtensions = []string{".exe", ".com", ".bat", ".cmd", ".ps1"}

// wrappedAgent is the Agent a wrapped command alerts as: its file's name without a Windows program
// extension, in lower case, with every run of other characters as one hyphen; "run" when nothing
// is left.
func wrappedAgent(command, goos string) string {
	separators := "/"
	if goos == "windows" {
		separators += `\`
	}
	name := command
	if i := strings.LastIndexAny(name, separators); i >= 0 {
		name = name[i+1:]
	}
	name = strings.ToLower(name)
	if goos == "windows" {
		for _, ext := range programExtensions {
			if trimmed, ok := strings.CutSuffix(name, ext); ok && trimmed != "" {
				name = trimmed
				break
			}
		}
	}
	var b strings.Builder
	hyphen := false
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if hyphen && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			hyphen = false
			continue
		}
		hyphen = true
	}
	if b.Len() == 0 {
		return "run"
	}
	return b.String()
}

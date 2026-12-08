// SPDX-License-Identifier: MIT

// Package cli is AgentBell's command shell: parsing, help, version, dispatch and exit codes
// (SPEC-001 §3.1 "Command contract").
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/astro05/AgentBell/internal/platform"
)

// Command is one `agentbell <name>` command, contributed by the module that owns it.
type Command struct {
	Name    string
	Summary string                 // one line for the command list
	Usage   string                 // full help text (usage line, flags, examples)
	Flags   func(fs *flag.FlagSet) // registers the command's own flags
	Run     func(ctx context.Context, env Env, args []string) error
}

// Env is what a command gets from the shell: its streams, the environment and the build.
type Env struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Terminal       platform.TerminalMode // filled by Run
	Dirs           platform.Dirs         // filled by Run, from Getenv
	Getenv         func(string) string
	Build          BuildInfo

	interrupted <-chan struct{} // closed on Ctrl+C; set by Run, so Confirm stops waiting
	commands    []Command       // every command, built-ins included; set by Run, for help
}

// BuildInfo is set by cmd/agentbell from -ldflags -X; empty values print as "dev" / "unknown".
type BuildInfo struct{ Version, Commit, Date string }

// Error is how a command reports a failure; Run prints it and maps it to an exit code.
type Error struct {
	Code    string // SPEC-001 §4.2
	Exit    int    // 1, 2 or 3
	Message string // shown as "agentbell: <Message> (<Code>)"

	hint string // a line printed after the message, instead of "Run 'agentbell help <cmd>' …"
}

// Error returns the message with its code, as the user sees it.
func (e *Error) Error() string { return e.Message + " (" + e.Code + ")" }

// The codes and exit codes the shell gives itself (SPEC-001 §3.2, §4.2).
const (
	codeUsage    = "E_USAGE"
	codeInternal = "E_INTERNAL"

	exitFailure     = 1
	exitUsage       = 2
	exitInterrupted = 130 // after Ctrl+C / SIGINT
)

// Run parses args, runs the command they name and returns the process exit code.
func Run(ctx context.Context, commands []Command, args []string, env Env) int {
	env.Terminal = detectTerminal(env)
	env.Dirs = platform.ResolveDirs(runtime.GOOS, env.Getenv, homeDir(env.Getenv))
	env.interrupted = ctx.Done()
	env.commands = append(append([]Command{}, commands...), helpCommand(), versionCommand())
	if len(args) == 0 {
		writeShortHelp(env.Stdout, env.commands)
		return 0
	}

	name, rest := args[0], args[1:]
	switch name {
	case "--version":
		name = "version"
	case "--help", "-h":
		name = "help"
	}
	cmd, ok := find(env.commands, name)
	if !ok {
		return report(env.Stderr, unknownCommand(name), "")
	}
	fs := flag.NewFlagSet(cmd.Name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	if cmd.Flags != nil {
		cmd.Flags(fs)
	}
	if err := fs.Parse(rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, _ = io.WriteString(env.Stdout, cmd.Usage)
			return 0
		}
		return report(env.Stderr, UsageError(err.Error()), cmd.Name)
	}
	if err := cmd.Run(ctx, env, fs.Args()); err != nil {
		if ctx.Err() != nil && errors.Is(err, context.Canceled) {
			return exitInterrupted // Ctrl+C: the user knows; nothing to print
		}
		return report(env.Stderr, err, cmd.Name)
	}
	return 0
}

// detectTerminal tells whether a person can answer on env's streams; in-memory streams (tests,
// other callers) never have one.
func detectTerminal(env Env) platform.TerminalMode {
	in, okIn := env.Stdin.(*os.File)
	out, okOut := env.Stdout.(*os.File)
	if !okIn || !okOut {
		return platform.TerminalNone
	}
	return platform.DetectTerminal(in, out, env.Getenv)
}

// homeDir is the user's home folder as the environment gives it.
func homeDir(getenv func(string) string) string {
	if runtime.GOOS == "windows" {
		return getenv("USERPROFILE")
	}
	return getenv("HOME")
}

func find(commands []Command, name string) (Command, bool) {
	for _, c := range commands {
		if c.Name == name {
			return c, true
		}
	}
	return Command{}, false
}

func unknownCommand(name string) *Error {
	return &Error{
		Code:    codeUsage,
		Exit:    exitUsage,
		Message: fmt.Sprintf("unknown command %q", name),
		hint:    "Run 'agentbell help' to see the commands.",
	}
}

// UsageError is the error of a command line that a command can't accept: E_USAGE, exit 2, and
// Run adds the pointer to the command's help.
func UsageError(message string) *Error {
	return &Error{Code: codeUsage, Exit: exitUsage, Message: message}
}

// ExtraArgument is the usage error for an argument a command doesn't take.
func ExtraArgument(arg string) *Error {
	return UsageError(fmt.Sprintf("unexpected argument %q", arg))
}

// report prints err as SPEC-001 §4.2 describes and returns its exit code. about is the command
// the error concerns, named in the usage hint.
func report(w io.Writer, err error, about string) int {
	var e *Error
	if !errors.As(err, &e) {
		// A programming mistake (Q3). Its text may hold paths or secrets, so it is never shown:
		// §4.2 sends it to the log, which this shell does not have yet (AC-08).
		e = &Error{Code: codeInternal, Exit: exitFailure, Message: "internal error"}
	}
	fmt.Fprintf(w, "agentbell: %s (%s)\n", e.Message, e.Code)
	switch {
	case e.hint != "":
		fmt.Fprintln(w, e.hint)
	case e.Code == codeUsage:
		fmt.Fprintf(w, "Run 'agentbell help %s' for its usage.\n", about)
	}
	return e.Exit
}

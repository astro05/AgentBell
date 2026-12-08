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
	"runtime/debug"
	"strings"
	"time"

	"github.com/astro05/AgentBell/internal/applog"
	"github.com/astro05/AgentBell/internal/platform"
)

// Command is one `agentbell <name>` command, contributed by the module that owns it.
type Command struct {
	Name    string
	Summary string                 // one line for the command list
	Usage   string                 // full help text (usage line, flags, examples)
	Flags   func(fs *flag.FlagSet) // registers the command's own flags
	Silent  bool                   // never writes to stdout or stderr; always exits 0 (INV-01)
	Hidden  bool                   // not listed in help (internal commands)
	Run     func(ctx context.Context, env Env, args []string) error
}

// Env is what a command gets from the shell: its streams, the environment and the build.
type Env struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Terminal       platform.TerminalMode // filled by Run
	Verbose        bool                  // --verbose; filled by Run
	Dirs           platform.Dirs         // filled by Run, from Getenv
	Log            *applog.Logger        // filled by Run
	Getenv         func(string) string
	Now            func() time.Time // nil: time.Now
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
	if env.Now == nil {
		env.Now = time.Now
	}
	started := env.Now()
	env.Terminal = detectTerminal(env)
	env.Dirs = platform.ResolveDirs(runtime.GOOS, env.Getenv, homeDir(env.Getenv))
	env.Log = applog.Open(env.Dirs.State)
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
	help := env.Stdout // where --help prints the command's usage
	if cmd.Silent {
		// INV-01: whatever happens below, nothing reaches the streams and the exit code is 0.
		// The one exception is the usage, for the person who asks for it: no Hook sends --help.
		env.Stdout, env.Stderr = io.Discard, io.Discard
		run(ctx, cmd, rest, env, started, help)
		return 0
	}
	return run(ctx, cmd, rest, env, started, help)
}

// run parses cmd's flags, runs it, and logs and reports its failure, if any. Asked for --help, it
// prints cmd's usage to help instead.
func run(ctx context.Context, cmd Command, args []string, env Env, started time.Time, help io.Writer) int {
	fs := flag.NewFlagSet(cmd.Name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&env.Verbose, "verbose", false, "") // a global flag: every command takes it
	if cmd.Flags != nil {
		cmd.Flags(fs)
	}
	err := fs.Parse(args)
	if env.Verbose {
		env.Log.EchoTo(env.Stderr) // for a Silent command, that is nowhere
	}
	switch {
	case errors.Is(err, flag.ErrHelp):
		_, _ = io.WriteString(help, cmd.Usage)
		return 0
	case err != nil:
		err = UsageError(err.Error())
	default:
		err = call(ctx, cmd, env, fs.Args())
	}
	if err == nil {
		return 0
	}
	if ctx.Err() != nil && errors.Is(err, context.Canceled) {
		return exitInterrupted // Ctrl+C: the user knows; nothing to print or log
	}
	shown, record := failure(err, env.Log)
	record.Cmd = strings.TrimPrefix(cmd.Name, "_") // an internal command, by its plain name
	record.DurationMs = env.Now().Sub(started).Milliseconds()
	env.Log.Write(record)
	return report(env.Stderr, shown, cmd.Name)
}

// call runs cmd; a panic comes back as an error instead of ending the process.
func call(ctx context.Context, cmd Command, env Env, args []string) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("panic: %v\n%s", v, debug.Stack()) // the value and the stack trace
		}
	}()
	return cmd.Run(ctx, env, args)
}

// failure turns a command's error into what the user sees and what the log gets (SPEC-001 §3.1
// "Log record", Q6). The text of a panic or of an untyped error (a programming mistake, Q3) may
// hold paths or secrets: it goes to the log only.
func failure(err error, log *applog.Logger) (shown *Error, record applog.Record) {
	if errors.As(err, &shown) {
		record = applog.Record{Level: applog.Error, Outcome: "error", Code: shown.Code}
		if shown.Code == codeUsage {
			record.Level = applog.Warn
		}
		return shown, record
	}
	shown = &Error{Code: codeInternal, Exit: exitFailure, Message: "internal error"}
	if log.Problem() == "" {
		shown.Message += "; details in " + log.Path()
	}
	return shown, applog.Record{Level: applog.Error, Outcome: err.Error(), Code: codeInternal}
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
func report(w io.Writer, e *Error, about string) int {
	fmt.Fprintf(w, "agentbell: %s (%s)\n", e.Message, e.Code)
	switch {
	case e.hint != "":
		fmt.Fprintln(w, e.hint)
	case e.Code == codeUsage:
		fmt.Fprintf(w, "Run 'agentbell help %s' for its usage.\n", about)
	}
	return e.Exit
}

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
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/astro05/AgentBell/internal/applog"
	"github.com/astro05/AgentBell/internal/cli/ui"
	"github.com/astro05/AgentBell/internal/config"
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
	Group   string                 // the help group it is listed under: GroupAlerts, GroupAgents or GroupUpkeep; "" lists it last
	// Passthrough: the first argument that isn't one of the command's flags starts its arguments,
	// and everything from there on is passed as it is, flags included (the Wrapper's command).
	Passthrough bool
	Run         func(ctx context.Context, env Env, args []string) error
}

// Env is what a command gets from the shell: its streams, the environment and the build.
type Env struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Terminal       platform.TerminalMode // filled by Run, unless set (tests stand in for a person)
	// Color: stdout is a terminal that shows colour, and neither NO_COLOR, TERM=dumb nor
	// --no-color says no (D15). Width: stdout's width in columns, 0 when it isn't a terminal (D16).
	// Both filled by Run.
	Color bool
	Width int
	// Console tells Run what a stream is: its width, and whether it shows colour. nil:
	// platform.Console, whose restore Run runs when the command returns (Q17). Tests inject it.
	Console        func(w io.Writer) (width int, color bool)
	Verbose        bool             // --verbose; filled by Run
	Config         config.Config    // the effective settings; filled by Run
	ConfigProblems []config.Problem // what Run found wrong with the config file
	Dirs           platform.Dirs    // filled by Run, from Getenv
	Log            *applog.Logger   // filled by Run
	Getenv         func(string) string
	Now            func() time.Time // nil: time.Now
	Build          BuildInfo

	interrupted <-chan struct{} // closed on Ctrl+C; set by Run, so Confirm stops waiting
	noColor     bool            // --no-color; set by run
	commands    []Command       // every command, built-ins included; set by Run, for help
}

// Style is the look of this run's stdout (REQ-002).
func (e Env) Style() ui.Style { return ui.Style{Color: e.Color, Width: e.Width} }

// ErrStyle is the look of this run's stderr, where the picker draws and questions are asked.
// Colour follows the rule of colorOn; without a Console (an Env not made by Run) there is none.
func (e Env) ErrStyle() ui.Style {
	if e.Console == nil {
		return ui.Style{}
	}
	width, _ := e.Console(e.Stderr)
	return ui.Style{Color: e.colorOn(e.Stderr), Width: width}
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
	if env.Terminal == platform.TerminalNone {
		env.Terminal = detectTerminal(env)
	}
	env.Dirs = platform.ResolveDirs(runtime.GOOS, env.Getenv, homeDir(env.Getenv))
	env.Config, env.ConfigProblems = config.Load(env.Dirs.ConfigFile)
	env.Log = applog.Open(env.Dirs.State)
	env.interrupted = ctx.Done()
	env.commands = append(append([]Command{}, commands...), configCommand(), helpCommand(), versionCommand())
	// A global flag may stand before the command: it goes to the command with the rest.
	at := 0
	for at < len(args) && isGlobalFlag(args[at]) {
		at++
	}
	// A Silent command (an Agent's Hook) prints nothing, so it leaves the console's mode alone: the
	// Agent may share that console and change the mode itself meanwhile.
	if cmd, ok := find(env.commands, argAt(args, at)); ok && cmd.Silent {
		env.Console = func(io.Writer) (int, bool) { return 0, false }
	} else if env.Console == nil {
		var restore func()
		env.Console, restore = consoles(env.Stdout, env.Stderr, env.Getenv)
		defer restore()
	}
	env.Width, _ = env.Console(env.Stdout)
	// Before a command reads its flags, --no-color may still stand anywhere on the line.
	env.noColor = noColorIn(args)
	env.Color = env.colorOn(env.Stdout)
	if at == len(args) {
		writeShortHelp(env.Stdout, env.commands, env.Style())
		return 0
	}

	name, rest := args[at], slices.Concat(args[:at], args[at+1:])
	switch name {
	case "--version":
		name = "version"
	case "--help", "-h":
		name = "help"
	}
	cmd, ok := find(env.commands, name)
	if !ok {
		return report(env.Stderr, unknownCommand(name, env.commands), "", env.ErrStyle())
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
	// The global flags: every command takes them.
	fs.BoolVar(&env.Verbose, flagVerbose, false, "")
	fs.BoolVar(&env.noColor, flagNoColor, false, "")
	if cmd.Flags != nil {
		cmd.Flags(fs)
	}
	flags, arguments := split(fs, args, cmd.Passthrough)
	err := fs.Parse(flags)
	if err != nil {
		env.noColor = noColorIn(flags) // parsing may have stopped before --no-color
	}
	env.Color = env.colorOn(env.Stdout)
	if env.Verbose {
		env.Log.EchoTo(env.Stderr) // for a Silent command, that is nowhere
	}
	switch {
	case errors.Is(err, flag.ErrHelp):
		writeUsage(help, cmd.Usage, env.Style())
		return 0
	case err != nil:
		err = flagError(err, flags)
	default:
		err = call(ctx, cmd, env, arguments)
	}
	if err == nil {
		return 0
	}
	var code ExitCode
	if errors.As(err, &code) {
		return int(code) // the command has said all there is to say
	}
	if errors.Is(err, ErrInterrupted) || (ctx.Err() != nil && errors.Is(err, context.Canceled)) {
		return exitInterrupted // Ctrl+C: the user knows; nothing to print or log
	}
	shown, record := failure(err, env.Log)
	record.Cmd = strings.TrimPrefix(cmd.Name, "_") // an internal command, by its plain name
	record.DurationMs = env.Now().Sub(started).Milliseconds()
	// A command run with --dry-run writes nothing anywhere, so not the record of its failure
	// either (SPEC-Setup-001 INV-07).
	if dry := fs.Lookup(flagDryRun); dry == nil || dry.Value.String() != "true" {
		env.Log.Write(record)
	}
	return report(env.Stderr, shown, cmd.Name, env.ErrStyle())
}

// split sorts a command line into its flags, each with its value, and its arguments, so that
// flags may come before or after arguments (SPEC-001 §3.2, EC-03). Everything after "--" is an
// argument, whatever it looks like, and so, with passthrough, is everything from the first
// argument on.
func split(fs *flag.FlagSet, args []string, passthrough bool) (flags, arguments []string) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return flags, append(arguments, args[i+1:]...)
		}
		// "-" alone is an argument (by custom, stdin), and so is a negative number.
		if _, err := strconv.ParseFloat(arg, 64); len(arg) < 2 || arg[0] != '-' || err == nil {
			if passthrough {
				return flags, append(arguments, args[i:]...)
			}
			arguments = append(arguments, arg)
			continue
		}
		flags = append(flags, arg)
		// A flag that takes a value, and doesn't carry it after "=", takes the next word.
		f := fs.Lookup(strings.TrimLeft(arg, "-"))
		if f == nil || i+1 == len(args) {
			continue
		}
		if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
			continue
		}
		i++
		flags = append(flags, args[i])
	}
	return flags, arguments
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

// argAt is args[at], or "" past its end.
func argAt(args []string, at int) string {
	if at < len(args) {
		return args[at]
	}
	return ""
}

// colorOn reports whether w may get colour codes (D15): it is a terminal that shows colour, and
// neither NO_COLOR, TERM=dumb nor --no-color says no. Stdout's answer is Env.Color; stderr's is
// for the lines Run and Confirm write there.
func (e Env) colorOn(w io.Writer) bool {
	_, color := e.Console(w)
	return color && !e.noColor && e.Getenv("NO_COLOR") == "" && e.Getenv("TERM") != "dumb"
}

// consoles asks platform.Console about stdout and stderr once, and answers for them; anything
// else is no terminal. restore puts both consoles back as they were (D15, Q17).
func consoles(stdout, stderr io.Writer, getenv func(string) string) (console func(io.Writer) (int, bool), restore func()) {
	outWidth, outColor, restoreOut := platform.Console(stdout, getenv)
	errWidth, errColor, restoreErr := platform.Console(stderr, getenv)
	outFile, _ := stdout.(*os.File)
	errFile, _ := stderr.(*os.File)
	console = func(w io.Writer) (int, bool) {
		// Only files are compared: an io.Writer of some other type may not be comparable.
		switch f, _ := w.(*os.File); {
		case f != nil && f == outFile:
			return outWidth, outColor
		case f != nil && f == errFile:
			return errWidth, errColor
		}
		return 0, false
	}
	return console, func() { restoreErr(); restoreOut() }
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

// unknownCommand is the usage error for a command that isn't one of commands. It names the
// command the user may have meant.
func unknownCommand(name string, commands []Command) *Error {
	var names []string
	for _, c := range commands {
		if !c.Hidden {
			names = append(names, c.Name)
		}
	}
	return &Error{
		Code:    codeUsage,
		Exit:    exitUsage,
		Message: fmt.Sprintf("unknown command %q", name) + didYouMean(name, names),
		hint:    "Run 'agentbell help' to see the commands.",
	}
}

// The global flags.
const (
	flagVerbose = "verbose"
	flagNoColor = "no-color"
	// flagDryRun is no global flag: the commands that have it promise to write nothing with it.
	flagDryRun = "dry-run"
)

// noColorIn reports whether args turn colour off with --no-color before "--" (D15), for what Run
// prints before a command has read its flags: the short help and an unknown command.
func noColorIn(args []string) bool {
	off := false
	for _, arg := range args {
		if arg == "--" {
			break
		}
		name, value, hasValue := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if strings.HasPrefix(arg, "-") && name == flagNoColor {
			on, err := strconv.ParseBool(value)
			off = !hasValue || (err == nil && on)
		}
	}
	return off
}

func isGlobalFlag(arg string) bool {
	arg, _, _ = strings.Cut(arg, "=") // --verbose=true
	for _, dashes := range []string{"--", "-"} {
		if name, ok := strings.CutPrefix(arg, dashes); ok {
			return name == flagVerbose || name == flagNoColor
		}
	}
	return false
}

// flagError turns an error of the flag package into a usage error in AgentBell's own words.
// flags is what was parsed: a flag is named as it was typed (--bogus, -b).
func flagError(err error, flags []string) *Error {
	typed := func(name string) string {
		for _, f := range flags {
			if rest := strings.TrimLeft(f, "-"); rest != f && (rest == name || strings.HasPrefix(rest, name+"=")) {
				return f[:len(f)-len(rest)] + name
			}
		}
		return "--" + name
	}
	// The flag package has no typed errors: its messages are read by their fixed beginnings.
	msg := err.Error()
	if name, ok := strings.CutPrefix(msg, "flag provided but not defined: -"); ok {
		return UsageError("unknown flag " + typed(name))
	}
	if name, ok := strings.CutPrefix(msg, "flag needs an argument: -"); ok {
		return UsageError("flag " + typed(name) + " needs a value")
	}
	if _, rest, ok := strings.Cut(msg, " for -"); ok && strings.HasPrefix(msg, "invalid boolean value ") {
		name, _, _ := strings.Cut(rest, ":")
		return UsageError("flag " + typed(name) + " is true or false")
	}
	return UsageError(msg)
}

// didYouMean is the end of an "unknown …" message: the one of names that is closest to typed,
// when it is at most two edits away (SPEC-001 §4.2 E_USAGE), else nothing.
func didYouMean(typed string, names []string) string {
	const farthest = 2
	best, bestDistance := "", farthest+1
	for _, name := range names {
		if d := editDistance(typed, name); d < bestDistance {
			best, bestDistance = name, d
		}
	}
	if best == "" {
		return ""
	}
	return fmt.Sprintf("; did you mean %q?", best)
}

// Suggest is the end of an "unknown …" message for something typed that is none of names:
// `; did you mean "x"?` for the closest name, or "" when none is close.
func Suggest(typed string, names []string) string { return didYouMean(typed, names) }

// editDistance counts the letters to add, drop or change to turn a into b, where two
// neighbouring letters that swapped places count as one change ("hlep" → "help").
func editDistance(a, b string) int {
	x, y := []rune(a), []rune(b)
	// rows[i][j] is the distance between the first i letters of x and the first j of y.
	rows := make([][]int, len(x)+1)
	for i := range rows {
		rows[i] = make([]int, len(y)+1)
		rows[i][0] = i
	}
	for j := range rows[0] {
		rows[0][j] = j
	}
	for i := 1; i <= len(x); i++ {
		for j := 1; j <= len(y); j++ {
			change := 1
			if x[i-1] == y[j-1] {
				change = 0
			}
			rows[i][j] = min(rows[i-1][j]+1, rows[i][j-1]+1, rows[i-1][j-1]+change)
			if i > 1 && j > 1 && x[i-1] == y[j-2] && x[i-2] == y[j-1] {
				rows[i][j] = min(rows[i][j], rows[i-2][j-2]+1)
			}
		}
	}
	return rows[len(x)][len(y)]
}

// ExitCode is the error of a command that ends with this exit code and has nothing to print or
// log: the Wrapper exits with its command's code (SPEC-Setup-001 INV-10).
type ExitCode int

func (c ExitCode) Error() string { return "exit status " + strconv.Itoa(int(c)) }

// UsageError is the error of a command line that a command can't accept: E_USAGE, exit 2, and
// Run adds the pointer to the command's help.
func UsageError(message string) *Error {
	return &Error{Code: codeUsage, Exit: exitUsage, Message: message}
}

// ExtraArgument is the usage error for an argument a command doesn't take.
func ExtraArgument(arg string) *Error {
	return UsageError(fmt.Sprintf("unexpected argument %q", arg))
}

// report prints err as SPEC-001 §4.2 describes and returns its exit code: on a terminal with
// colour the error line is red and the hint dim (Q-03). about is the command the error concerns,
// named in the usage hint.
func report(w io.Writer, e *Error, about string, st ui.Style) int {
	hint := e.hint
	if hint == "" && e.Code == codeUsage {
		hint = fmt.Sprintf("Run 'agentbell help %s' for its usage.", about)
	}
	text := st.Error(fmt.Sprintf("agentbell: %s (%s)", e.Message, e.Code)) + "\n"
	if hint != "" {
		text += st.Dim(hint) + "\n"
	}
	_, _ = io.WriteString(w, text)
	return e.Exit
}

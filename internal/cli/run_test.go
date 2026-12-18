// SPDX-License-Identifier: MIT

package cli_test

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/applog"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
)

type streams struct{ stdout, stderr bytes.Buffer }

// testEnv gives cli.Run in-memory streams and an empty environment, as a test harness would.
func testEnv(s *streams, stdin string) cli.Env {
	return cli.Env{
		Stdin:  strings.NewReader(stdin),
		Stdout: &s.stdout,
		Stderr: &s.stderr,
		Getenv: func(string) string { return "" },
	}
}

// withState gives env a state folder under dir on every OS, and returns the log file's path.
func withState(env cli.Env, dir string) (cli.Env, string) {
	env.Getenv = func(name string) string {
		if name == "XDG_STATE_HOME" || name == "LOCALAPPDATA" {
			return dir
		}
		return ""
	}
	return env, filepath.Join(dir, "agentbell", "agentbell.log")
}

// logLines reads the log's records, without their time; nil when there is no log.
func logLines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	for i, line := range lines {
		_, lines[i], _ = strings.Cut(line, " ")
	}
	return lines
}

func TestSilentCommands(t *testing.T) {
	t.Run("SPEC-001-AC-07 a Silent command exits 0 with no output, and its failure is logged", func(t *testing.T) {
		const usage = "Usage: agentbell quiet-fails\n"
		commands := []cli.Command{
			{Name: "quiet-fails", Usage: usage, Silent: true, Run: func(_ context.Context, env cli.Env, _ []string) error {
				fmt.Fprintln(env.Stdout, "on stdout")
				fmt.Fprintln(env.Stderr, "on stderr")
				return &cli.Error{Code: "E_TEST_FAILED", Exit: 1, Message: "it failed"}
			}},
			{Name: "quiet-panics", Silent: true, Run: func(context.Context, cli.Env, []string) error {
				panic("boom")
			}},
			// An internal command: the log names it without the "_" that marks it.
			{Name: "_inner", Silent: true, Hidden: true, Run: func(context.Context, cli.Env, []string) error {
				return &cli.Error{Code: "E_TEST_FAILED", Exit: 1, Message: "it failed"}
			}},
		}
		for _, tc := range []struct {
			args   []string
			want   string // the record, up to its duration
			stdout string
		}{
			{[]string{"quiet-fails"}, "level=error cmd=quiet-fails agent= event= outcome=error code=E_TEST_FAILED duration_ms=", ""},
			{[]string{"_inner"}, "level=error cmd=inner agent= event= outcome=error code=E_TEST_FAILED duration_ms=", ""},
			{[]string{"quiet-fails", "--bogus"}, "level=warn cmd=quiet-fails agent= event= outcome=error code=E_USAGE duration_ms=", ""},
			// The one thing a Silent command prints: its usage, for the person who asks for it.
			{[]string{"quiet-fails", "--help"}, "", usage},
			{[]string{"quiet-fails", "-h"}, "", usage},
			{[]string{"_inner", "--help"}, "", ""}, // an internal command has none
		} {
			var s streams
			env, log := withState(testEnv(&s, ""), t.TempDir())
			if got := cli.Run(context.Background(), commands, tc.args, env); got != 0 {
				t.Errorf("%v: exit %d; want 0", tc.args, got)
			}
			if s.stdout.String() != tc.stdout || s.stderr.Len() != 0 {
				t.Errorf("%v: stdout %q, stderr %q; want stdout %q and no stderr", tc.args, s.stdout.String(), s.stderr.String(), tc.stdout)
			}
			lines := logLines(t, log)
			switch {
			case tc.want == "" && len(lines) != 0:
				t.Errorf("%v: the log has %q; want no record", tc.args, lines)
			case tc.want != "" && (len(lines) != 1 || !strings.HasPrefix(lines[0], tc.want)):
				t.Errorf("%v: the log has %q; want one record starting %q", tc.args, lines, tc.want)
			}
		}

		var s streams
		env, log := withState(testEnv(&s, ""), t.TempDir())
		if got := cli.Run(context.Background(), commands, []string{"quiet-panics"}, env); got != 0 {
			t.Errorf("quiet-panics: exit %d; want 0", got)
		}
		if s.stdout.Len() != 0 || s.stderr.Len() != 0 {
			t.Errorf("quiet-panics: stdout %q, stderr %q; want both empty", s.stdout.String(), s.stderr.String())
		}
		lines := logLines(t, log)
		if len(lines) != 1 || !strings.HasPrefix(lines[0], `level=error cmd=quiet-panics agent= event= outcome="panic: boom`) || !strings.Contains(lines[0], " code=E_INTERNAL duration_ms=") {
			t.Errorf("quiet-panics: the log has %q; want one record with the panic and code E_INTERNAL", lines)
		}
	})
}

func TestInternalErrors(t *testing.T) {
	t.Run("SPEC-001-AC-08 a panic shows one line and leaves its stack trace in the log", func(t *testing.T) {
		commands := []cli.Command{
			{Name: "panics", Run: func(context.Context, cli.Env, []string) error {
				panic("boom " + strings.Repeat("x", 6000))
			}},
			{Name: "untyped", Run: func(context.Context, cli.Env, []string) error {
				return errors.New("open /secret/thing: access denied") // a programming mistake (Q3)
			}},
		}

		var s streams
		env, log := withState(testEnv(&s, ""), t.TempDir())
		got := cli.Run(context.Background(), commands, []string{"panics"}, env)
		wantErr := "agentbell: internal error; details in " + log + " (E_INTERNAL)\n"
		if got != 1 || s.stderr.String() != wantErr || s.stdout.Len() != 0 {
			t.Errorf("panics: exit %d, stdout %q, stderr %q; want exit 1, no stdout and stderr %q", got, s.stdout.String(), s.stderr.String(), wantErr)
		}
		lines := logLines(t, log)
		if len(lines) != 1 {
			t.Fatalf("panics: the log has %d records; want 1", len(lines))
		}
		outcome, rest, _ := strings.Cut(strings.TrimPrefix(lines[0], "level=error cmd=panics agent= event= outcome="), ` code=`)
		if !strings.HasPrefix(outcome, `"panic: boom xxx`) || !strings.HasPrefix(rest, "E_INTERNAL duration_ms=") {
			t.Errorf("panics: the record is %.120q…; want level error, the panic as outcome, code E_INTERNAL", lines[0])
		}
		// The value is cut to 4 KiB (far more than the 200 bytes of other values).
		if text, err := strconv.Unquote(outcome); err != nil || len(text) != 4096 {
			t.Errorf("panics: the outcome holds %d bytes (unquote error: %v); want the first 4096 of the panic and its stack trace", len(text), err)
		}

		// With a short panic value, the stack trace follows it.
		short := []cli.Command{{Name: "panics", Run: func(context.Context, cli.Env, []string) error { panic("boom") }}}
		s = streams{}
		env, log = withState(testEnv(&s, ""), t.TempDir())
		cli.Run(context.Background(), short, []string{"panics"}, env)
		if lines := logLines(t, log); len(lines) != 1 || !strings.Contains(lines[0], "goroutine ") || !strings.Contains(lines[0], "run_test.go") {
			t.Errorf("a short panic: the log has %q; want the stack trace, naming this test file", lines)
		}
		if strings.Contains(s.stderr.String(), "goroutine") {
			t.Errorf("a short panic: the stack trace reached the screen: %q", s.stderr.String())
		}

		// An untyped error is shown the same way; its text goes to the log only.
		s = streams{}
		env, log = withState(testEnv(&s, ""), t.TempDir())
		got = cli.Run(context.Background(), commands, []string{"untyped"}, env)
		wantErr = "agentbell: internal error; details in " + log + " (E_INTERNAL)\n"
		if got != 1 || s.stderr.String() != wantErr {
			t.Errorf("untyped: exit %d, stderr %q; want exit 1 and %q", got, s.stderr.String(), wantErr)
		}
		want := `level=error cmd=untyped agent= event= outcome="open /secret/thing: access denied" code=E_INTERNAL duration_ms=`
		if lines := logLines(t, log); len(lines) != 1 || !strings.HasPrefix(lines[0], want) {
			t.Errorf("untyped: the log has %q; want one record starting %q", lines, want)
		}

		// Without a log that can be written, the line doesn't point to one (EC-13).
		s = streams{}
		env, log = withState(testEnv(&s, ""), t.TempDir())
		if err := os.MkdirAll(log, 0o700); err != nil { // a folder has the log file's name
			t.Fatal(err)
		}
		got = cli.Run(context.Background(), commands, []string{"panics"}, env)
		if wantErr = "agentbell: internal error (E_INTERNAL)\n"; got != 1 || s.stderr.String() != wantErr {
			t.Errorf("panics, no log: exit %d, stderr %q; want exit 1 and %q", got, s.stderr.String(), wantErr)
		}
	})
}

func TestVerbose(t *testing.T) {
	t.Run("SPEC-001-AC-30 --verbose also shows log records on stderr, except for a Silent command", func(t *testing.T) {
		logs := func(_ context.Context, env cli.Env, _ []string) error {
			env.Log.Write(applog.Record{Cmd: "logs", Outcome: "did-it"})
			return nil
		}
		commands := []cli.Command{{Name: "logs", Run: logs}, {Name: "quiet-logs", Silent: true, Run: logs}}

		for _, tc := range []struct {
			args []string
			echo bool
		}{
			{[]string{"logs", "--verbose"}, true},
			{[]string{"logs"}, false},
			{[]string{"quiet-logs", "--verbose"}, false},
		} {
			var s streams
			env, log := withState(testEnv(&s, ""), t.TempDir())
			if got := cli.Run(context.Background(), commands, tc.args, env); got != 0 {
				t.Errorf("%v: exit %d; want 0", tc.args, got)
			}
			file, err := os.ReadFile(log)
			if err != nil || !strings.HasSuffix(string(file), " level=info cmd=logs agent= event= outcome=did-it code= duration_ms=0\n") || strings.Count(string(file), "\n") != 1 {
				t.Errorf("%v: the log holds %q (read error: %v); want the one record", tc.args, file, err)
			}
			want := ""
			if tc.echo {
				want = string(file) // the same line, in the same form
			}
			if s.stderr.String() != want || s.stdout.Len() != 0 {
				t.Errorf("%v: stdout %q, stderr %q; want no stdout and stderr %q", tc.args, s.stdout.String(), s.stderr.String(), want)
			}
		}
	})
}

func TestColorAndWidth(t *testing.T) {
	t.Run("SPEC-001-AC-55 colour only on a terminal that shows it, without NO_COLOR, TERM=dumb or --no-color", func(t *testing.T) {
		terminal := func(io.Writer) (int, bool) { return 100, true }
		notTerminal := func(io.Writer) (int, bool) { return 0, false }
		for _, c := range []struct {
			name      string
			console   func(io.Writer) (int, bool)
			env       map[string]string
			args      []string
			wantColor bool
			wantWidth int
		}{
			{"a terminal with colour", terminal, nil, nil, true, 100},
			{"NO_COLOR=1", terminal, map[string]string{"NO_COLOR": "1"}, nil, false, 100},
			{"TERM=dumb", terminal, map[string]string{"TERM": "dumb"}, nil, false, 100},
			{"--no-color", terminal, nil, []string{"--no-color"}, false, 100},
			{"not a terminal", notTerminal, nil, nil, false, 0},
		} {
			var seen cli.Env
			look := cli.Command{Name: "look", Run: func(_ context.Context, env cli.Env, _ []string) error {
				seen = env
				return nil
			}}
			var s streams
			env := testEnv(&s, "")
			env.Console = c.console
			env.Getenv = func(name string) string { return c.env[name] }
			if code := cli.Run(context.Background(), []cli.Command{look}, append([]string{"look"}, c.args...), env); code != 0 {
				t.Fatalf("%s: exit %d, stderr %q", c.name, code, s.stderr.String())
			}
			if seen.Color != c.wantColor || seen.Width != c.wantWidth {
				t.Errorf("%s: Color %v, Width %d; want Color %v, Width %d", c.name, seen.Color, seen.Width, c.wantColor, c.wantWidth)
			}
			if style := seen.Style(); style.Color != c.wantColor || style.Width != c.wantWidth {
				t.Errorf("%s: Style() is %+v; want the same Color and Width as Env", c.name, style)
			}
			// The console here answers the same for stderr: ErrStyle follows the same rule.
			if style := seen.ErrStyle(); style.Color != c.wantColor || style.Width != c.wantWidth {
				t.Errorf("%s: ErrStyle() is %+v; want Color %v, Width %d", c.name, style, c.wantColor, c.wantWidth)
			}
		}
		// Stdout redirected, stderr a terminal (the picker and questions): each has its own style.
		var seen cli.Env
		look := cli.Command{Name: "look", Run: func(_ context.Context, env cli.Env, _ []string) error {
			seen = env
			return nil
		}}
		var s streams
		env := testEnv(&s, "")
		env.Console = func(w io.Writer) (int, bool) {
			if w == env.Stderr {
				return 80, true
			}
			return 0, false
		}
		env.Getenv = func(string) string { return "" }
		if code := cli.Run(context.Background(), []cli.Command{look}, []string{"look"}, env); code != 0 {
			t.Fatalf("exit %d, stderr %q", code, s.stderr.String())
		}
		if out, errs := seen.Style(), seen.ErrStyle(); out.Color || out.Width != 0 || !errs.Color || errs.Width != 80 {
			t.Errorf("Style() %+v, ErrStyle() %+v; want no colour on stdout, and colour, width 80 on stderr", out, errs)
		}
	})
}

func TestConfirmWithoutTerminal(t *testing.T) {
	t.Run("SPEC-001-AC-11 a confirmation without a terminal asks for --yes instead", func(t *testing.T) {
		changed := false
		apply := func() cli.Command {
			var yes bool
			return cli.Command{
				Name:  "apply",
				Flags: func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "") },
				Run: func(_ context.Context, env cli.Env, _ []string) error {
					if !yes {
						ok, err := env.Confirm("Apply?", "--yes")
						if err != nil || !ok {
							return err
						}
					}
					changed = true
					return nil
				},
			}
		}

		var s streams // in-memory streams: no person can answer
		got := cli.Run(context.Background(), []cli.Command{apply()}, []string{"apply"}, testEnv(&s, "y\n"))
		stderr := s.stderr.String()
		if got != 2 || !strings.Contains(stderr, "--yes") || !strings.Contains(stderr, "(E_NEEDS_TERMINAL)") {
			t.Errorf("without --yes: exit %d, stderr %q; want exit 2 and E_NEEDS_TERMINAL naming --yes", got, stderr)
		}
		if strings.Contains(stderr, "Apply?") {
			t.Errorf("without --yes: the question was asked: %q", stderr)
		}
		if changed {
			t.Error("without --yes: the change was made")
		}

		s = streams{}
		if got := cli.Run(context.Background(), []cli.Command{apply()}, []string{"apply", "--yes"}, testEnv(&s, "")); got != 0 || !changed {
			t.Errorf("with --yes: exit %d, changed %v; want exit 0 and the change made", got, changed)
		}

		// A terminal mode set by the caller is kept: a test stands in for a person who answers.
		changed, s = false, streams{}
		env := testEnv(&s, "y\n")
		env.Terminal = platform.TerminalLine
		if got := cli.Run(context.Background(), []cli.Command{apply()}, []string{"apply"}, env); got != 0 || !changed || s.stderr.String() != "? Apply? [y/N] " {
			t.Errorf("a person who answers y: exit %d, changed %v, stderr %q; want exit 0, the question and the change made", got, changed, s.stderr.String())
		}
	})
}

func TestExitCodes(t *testing.T) {
	t.Run("SPEC-001-AC-06 exit codes 0, 1, 3 and 130", func(t *testing.T) {
		changed := false
		commands := []cli.Command{
			{Name: "ok", Run: func(context.Context, cli.Env, []string) error { return nil }},
			{Name: "fails", Run: func(context.Context, cli.Env, []string) error {
				return &cli.Error{Code: "E_TEST_FAILED", Exit: 1, Message: "it failed"}
			}},
			{Name: "partial", Run: func(context.Context, cli.Env, []string) error {
				return &cli.Error{Code: "E_TEST_PARTIAL", Exit: 3, Message: "some items failed"}
			}},
			{Name: "untyped", Run: func(context.Context, cli.Env, []string) error {
				return errors.New("open C:\\secret\\thing: access denied") // a programming mistake (Q3)
			}},
			{Name: "interrupted", Run: func(ctx context.Context, _ cli.Env, _ []string) error {
				select {
				case <-ctx.Done(): // the user pressed Ctrl+C before anything was changed
					return ctx.Err()
				case <-time.After(5 * time.Second): // only reached if Run didn't pass the interrupt on
					changed = true
					return nil
				}
			}},
		}

		for _, tc := range []struct {
			name, stderr string
			exit         int
		}{
			{"ok", "", 0},
			{"fails", "agentbell: it failed (E_TEST_FAILED)\n", 1},
			{"partial", "agentbell: some items failed (E_TEST_PARTIAL)\n", 3},
		} {
			var s streams
			if got := cli.Run(context.Background(), commands, []string{tc.name}, testEnv(&s, "")); got != tc.exit {
				t.Errorf("%s: exit %d; want %d", tc.name, got, tc.exit)
			}
			if s.stderr.String() != tc.stderr {
				t.Errorf("%s: stderr %q; want %q", tc.name, s.stderr.String(), tc.stderr)
			}
		}

		// An error that isn't a *cli.Error is E_INTERNAL, and its text never reaches the screen (§4.2, Q3).
		// AC-08 checks the whole line once the log exists ("details in <log path>").
		var s streams
		got := cli.Run(context.Background(), commands, []string{"untyped"}, testEnv(&s, ""))
		stderr := s.stderr.String()
		if got != 1 || !strings.HasPrefix(stderr, "agentbell: internal error") || !strings.HasSuffix(stderr, " (E_INTERNAL)\n") {
			t.Errorf("untyped: exit %d, stderr %q; want exit 1 and \"agentbell: internal error… (E_INTERNAL)\"", got, stderr)
		}
		if strings.Contains(stderr, "secret") {
			t.Errorf("untyped: the error text reached the screen: %q", stderr)
		}

		ctx, interrupt := context.WithCancel(context.Background())
		interrupt()
		s = streams{}
		if got := cli.Run(ctx, commands, []string{"interrupted"}, testEnv(&s, "")); got != 130 {
			t.Errorf("interrupted: exit %d; want 130", got)
		}
		if changed {
			t.Error("interrupted: the command changed something")
		}

		// A command that ends with an exit code of its own (the Wrapper): that code, and nothing
		// printed or logged.
		exits := []cli.Command{{Name: "exits", Run: func(context.Context, cli.Env, []string) error { return cli.ExitCode(42) }}}
		s = streams{}
		env0, log0 := withState(testEnv(&s, ""), t.TempDir())
		if got := cli.Run(context.Background(), exits, []string{"exits"}, env0); got != 42 || s.stdout.Len()+s.stderr.Len() != 0 || logLines(t, log0) != nil {
			t.Errorf("ExitCode(42): exit %d, stdout %q, stderr %q, log %q; want 42 and nothing", got, s.stdout.String(), s.stderr.String(), logLines(t, log0))
		}

		// Cancelled by a key at a prompt (Esc, q, Ctrl+C read in raw mode): 130 too, and nothing
		// printed or logged, as after the signal.
		cancelled := []cli.Command{{Name: "cancelled", Run: func(context.Context, cli.Env, []string) error { return cli.ErrInterrupted }}}
		s = streams{}
		env, log := withState(testEnv(&s, ""), t.TempDir())
		if got := cli.Run(context.Background(), cancelled, []string{"cancelled"}, env); got != 130 || s.stdout.Len()+s.stderr.Len() != 0 || logLines(t, log) != nil {
			t.Errorf("cancelled at a prompt: exit %d, stdout %q, stderr %q, log %q; want 130 and nothing", got, s.stdout.String(), s.stderr.String(), logLines(t, log))
		}
	})
}

func TestFlagsAndArguments(t *testing.T) {
	t.Run("SPEC-001-AC-05 flags may come before or after arguments, and -- ends the flags", func(t *testing.T) {
		var (
			got  []string
			loud bool
			name string
		)
		commands := []cli.Command{{
			Name: "x",
			Flags: func(fs *flag.FlagSet) {
				loud, name = false, ""
				fs.BoolVar(&loud, "loud", false, "")
				fs.StringVar(&name, "name", "", "")
			},
			Run: func(_ context.Context, _ cli.Env, args []string) error {
				got = args
				return nil
			},
		}}
		for _, tc := range []struct {
			args     []string
			want     string // the arguments the command receives, joined with "|"
			wantLoud bool
			wantName string
		}{
			{[]string{"x", "--", "--not-a-flag"}, "--not-a-flag", false, ""},
			{[]string{"x", "a", "--loud", "b"}, "a|b", true, ""},
			{[]string{"x", "--loud", "a", "b"}, "a|b", true, ""},
			{[]string{"x", "a", "--name", "n", "b", "--", "--loud", "--"}, "a|b|--loud|--", false, "n"},
			{[]string{"x", "a", "--name=n"}, "a", false, "n"},
			{[]string{"x", "--name", "--loud", "a"}, "a", false, "--loud"}, // a flag's value is whatever follows it
			{[]string{"x", "-", "a"}, "-|a", false, ""},                    // "-" alone is an argument
			{[]string{"--verbose", "x", "a"}, "a", false, ""},              // a global flag may come first
			{[]string{"--no-color", "--verbose", "x", "--loud"}, "", true, ""},
			{[]string{"x", "a", "--no-color"}, "a", false, ""},
		} {
			var s streams
			got = nil
			if code := cli.Run(t.Context(), commands, tc.args, testEnv(&s, "")); code != 0 || s.stderr.Len() != 0 {
				t.Errorf("%v: exit %d, stderr %q; want exit 0", tc.args, code, s.stderr.String())
				continue
			}
			if joined := strings.Join(got, "|"); joined != tc.want || loud != tc.wantLoud || name != tc.wantName {
				t.Errorf("%v: the command got the arguments %q, --loud %t, --name %q; want %q, %t, %q",
					tc.args, joined, loud, name, tc.want, tc.wantLoud, tc.wantName)
			}
		}

		// A Passthrough command (the Wrapper) takes everything from its first argument on as it is.
		var agent string
		wrapper := []cli.Command{{
			Name:        "w",
			Passthrough: true,
			Flags:       func(fs *flag.FlagSet) { agent = ""; fs.StringVar(&agent, "agent", "", "") },
			Run: func(_ context.Context, _ cli.Env, args []string) error {
				got = args
				return nil
			},
		}}
		for _, tc := range []struct {
			args        []string
			want, agent string
		}{
			{[]string{"w", "--agent", "a", "tool", "--agent", "b", "-x"}, "tool|--agent|b|-x", "a"},
			{[]string{"w", "--", "tool", "--verbose"}, "tool|--verbose", ""},
			{[]string{"--verbose", "w", "tool", "--", "x"}, "tool|--|x", ""},
		} {
			var s streams
			got = nil
			if code := cli.Run(t.Context(), wrapper, tc.args, testEnv(&s, "")); code != 0 || strings.Join(got, "|") != tc.want || agent != tc.agent {
				t.Errorf("%v: exit %d, arguments %q, --agent %q; want %q, %q", tc.args, code, strings.Join(got, "|"), agent, tc.want, tc.agent)
			}
		}

		// With no command at all, a global flag changes nothing: the short help.
		var s streams
		if code := cli.Run(t.Context(), commands, []string{"--no-color"}, testEnv(&s, "")); code != 0 || !strings.Contains(s.stdout.String(), "\nUsage: agentbell <command>") {
			t.Errorf("--no-color alone: exit %d, stdout %q; want the short help", code, s.stdout.String())
		}
	})

	t.Run("SPEC-001-AC-03 an unknown command or flag is a usage error that says what was meant", func(t *testing.T) {
		commands := []cli.Command{
			{Name: "status", Flags: func(fs *flag.FlagSet) { fs.String("name", "", "") }, Run: func(context.Context, cli.Env, []string) error { return nil }},
			{Name: "_inner", Hidden: true, Run: func(context.Context, cli.Env, []string) error { return nil }},
		}
		for _, tc := range []struct {
			args []string
			want string // the first line on stderr
		}{
			{[]string{"statsu"}, `agentbell: unknown command "statsu"; did you mean "status"? (E_USAGE)`},
			{[]string{"stat"}, `agentbell: unknown command "stat"; did you mean "status"? (E_USAGE)`},
			{[]string{"hlep"}, `agentbell: unknown command "hlep"; did you mean "help"? (E_USAGE)`},
			{[]string{"st"}, `agentbell: unknown command "st" (E_USAGE)`},       // too far from any command
			{[]string{"inner"}, `agentbell: unknown command "inner" (E_USAGE)`}, // an internal command is never suggested
			{[]string{"status", "--bogus"}, `agentbell: unknown flag --bogus (E_USAGE)`},
			{[]string{"status", "-b"}, `agentbell: unknown flag -b (E_USAGE)`},
			{[]string{"status", "x", "--bogus=1"}, `agentbell: unknown flag --bogus (E_USAGE)`},
			{[]string{"status", "--name"}, `agentbell: flag --name needs a value (E_USAGE)`},
			{[]string{"status", "--verbose=perhaps"}, `agentbell: flag --verbose is true or false (E_USAGE)`},
		} {
			var s streams
			code := cli.Run(t.Context(), commands, tc.args, testEnv(&s, ""))
			first, _, _ := strings.Cut(s.stderr.String(), "\n")
			if code != 2 || first != tc.want || s.stdout.Len() != 0 {
				t.Errorf("%v: exit %d, stdout %q, stderr %q; want exit 2 and the first line %q", tc.args, code, s.stdout.String(), s.stderr.String(), tc.want)
			}
		}
	})
}

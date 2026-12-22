// SPDX-License-Identifier: MIT

package cli_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
)

// The codes a test expects around styled text (SPEC-001 §3.1 "Output style").
func bold(s string) string { return "\x1b[1m" + s + "\x1b[0m" }
func dim(s string) string  { return "\x1b[2m" + s + "\x1b[0m" }
func red(s string) string  { return "\x1b[31m" + s + "\x1b[0m" }
func cyan(s string) string { return "\x1b[36m" + s + "\x1b[0m" }

// colourOn answers for the streams of env: stdout and stderr are terminals with colour when the
// flags say so, 100 columns wide; anything else is no terminal.
func colourOn(env *cli.Env, stdout, stderr bool) {
	out, errs := env.Stdout, env.Stderr
	env.Console = func(w io.Writer) (int, bool) {
		switch {
		case w == out && stdout, w == errs && stderr:
			return 100, true
		}
		return 0, false
	}
}

func TestHelpGroups(t *testing.T) {
	t.Run("SPEC-001-AC-52 help lists the commands under their groups, with bold headings and cyan names", func(t *testing.T) {
		noop := func(context.Context, cli.Env, []string) error { return nil }
		commands := []cli.Command{
			{Name: "setup", Group: "Agents", Summary: "Add hooks", Run: noop},
			{Name: "test", Group: "Alerts", Summary: "Play each Sound", Run: noop},
			{Name: "other", Summary: "Something else", Run: noop},
			{Name: "doctor", Group: "Help and upkeep", Summary: "Explain the setup", Run: noop},
			{Name: "_inner", Hidden: true, Group: "Alerts", Summary: "Never listed", Run: noop},
		}
		const piped = "AgentBell · an alert when your AI coding agent is done, waiting for you, or stops on an error\n" +
			"\n" +
			"Usage: agentbell <command> [flags] [arguments]\n" +
			"\n" +
			"Alerts\n" +
			"  test     Play each Sound\n" +
			"\n" +
			"Agents\n" +
			"  setup    Add hooks\n" +
			"\n" +
			"Help and upkeep\n" +
			"  doctor   Explain the setup\n" +
			"  config   Show or change AgentBell's settings\n" +
			"  help     Show help for AgentBell or for one command\n" +
			"  version  Print AgentBell's version\n" +
			"\n" +
			"  other    Something else\n" +
			"\n" +
			"Run 'agentbell help <command>' for a command's flags and examples.\n"
		coloured := bold("AgentBell") + " · an alert when your AI coding agent is done, waiting for you, or stops on an error\n" +
			"\n" +
			bold("Usage:") + " agentbell <command> [flags] [arguments]\n" +
			"\n" +
			bold("Alerts") + "\n" +
			"  " + cyan("test") + "     Play each Sound\n" +
			"\n" +
			bold("Agents") + "\n" +
			"  " + cyan("setup") + "    Add hooks\n" +
			"\n" +
			bold("Help and upkeep") + "\n" +
			"  " + cyan("doctor") + "   Explain the setup\n" +
			"  " + cyan("config") + "   Show or change AgentBell's settings\n" +
			"  " + cyan("help") + "     Show help for AgentBell or for one command\n" +
			"  " + cyan("version") + "  Print AgentBell's version\n" +
			"\n" +
			"  " + cyan("other") + "    Something else\n" +
			"\n" +
			"Run 'agentbell help <command>' for a command's flags and examples.\n"

		for _, args := range [][]string{nil, {"help"}, {"--help"}} {
			var s streams
			env := testEnv(&s, "")
			colourOn(&env, true, true)
			if code := cli.Run(t.Context(), commands, args, env); code != 0 || s.stdout.String() != coloured || s.stderr.Len() != 0 {
				t.Errorf("%q on a terminal: exit %d, stderr %q, stdout:\n%q\nwant:\n%q", args, code, s.stderr.String(), s.stdout.String(), coloured)
			}
			s = streams{}
			env = testEnv(&s, "")
			colourOn(&env, false, true)
			if code := cli.Run(t.Context(), commands, args, env); code != 0 || s.stdout.String() != piped || s.stderr.Len() != 0 {
				t.Errorf("%q piped: exit %d, stderr %q, stdout:\n%q\nwant:\n%q", args, code, s.stderr.String(), s.stdout.String(), piped)
			}
		}
		// --no-color alone still means no colour; --no-color=false leaves it on.
		for args, want := range map[string]string{"--no-color": piped, "--no-color=true": piped, "--no-color=false": coloured} {
			var s streams
			env := testEnv(&s, "")
			colourOn(&env, true, true)
			if code := cli.Run(t.Context(), commands, []string{args}, env); code != 0 || s.stdout.String() != want {
				t.Errorf("%s: exit %d, stdout:\n%q\nwant:\n%q", args, code, s.stdout.String(), want)
			}
		}
		// A command's --help stops the flags being read: a --no-color after it still counts.
		var s streams
		env := testEnv(&s, "")
		colourOn(&env, true, true)
		if code := cli.Run(t.Context(), commands, []string{"config", "--help", "--no-color"}, env); code != 0 || strings.Contains(s.stdout.String(), "\x1b") {
			t.Errorf("config --help --no-color: exit %d, stdout %q; want no escape codes", code, s.stdout.String())
		}

		// A command's own help: the words that start its sections are bold on a terminal.
		for _, args := range [][]string{{"help", "config"}, {"config", "--help"}} {
			var s streams
			env := testEnv(&s, "")
			colourOn(&env, true, true)
			if code := cli.Run(t.Context(), commands, args, env); code != 0 {
				t.Fatalf("%q: exit %d, stderr %q", args, code, s.stderr.String())
			}
			out := s.stdout.String()
			for _, want := range []string{bold("Usage:") + " agentbell config path\n", "\n" + bold("Keys:") + "\n", "\n" + bold("Flags:") + "\n"} {
				if !strings.Contains(out, want) {
					t.Errorf("%q on a terminal: stdout %q; want it to hold %q", args, out, want)
				}
			}
			s = streams{}
			env = testEnv(&s, "")
			colourOn(&env, false, true)
			if code := cli.Run(t.Context(), commands, args, env); code != 0 || strings.Contains(s.stdout.String(), "\x1b") || !strings.HasPrefix(s.stdout.String(), "Usage: agentbell config path\n") {
				t.Errorf("%q piped: exit %d, stdout %q; want the usage without escape codes", args, code, s.stdout.String())
			}
		}
	})
}

func TestErrorLines(t *testing.T) {
	t.Run("SPEC-001-AC-54 on a terminal with colour, an error line is red and its hint dim", func(t *testing.T) {
		const message = `agentbell: unknown command "confg"; did you mean "config"? (E_USAGE)`
		const hint = "Run 'agentbell help' to see the commands."
		for _, c := range []struct {
			name   string
			args   []string
			colour bool
			want   string
		}{
			{"colour", []string{"confg", "list"}, true, red(message) + "\n" + dim(hint) + "\n"},
			{"no colour", []string{"confg", "list"}, false, message + "\n" + hint + "\n"},
			{"--no-color", []string{"--no-color", "confg", "list"}, true, message + "\n" + hint + "\n"},
			{"--no-color after it", []string{"confg", "list", "--no-color"}, true, message + "\n" + hint + "\n"},
			// An error of a command, after its flags were read.
			{"a command's error", []string{"config", "list", "--bogus"}, true,
				red("agentbell: unknown flag --bogus (E_USAGE)") + "\n" + dim("Run 'agentbell help config' for its usage.") + "\n"},
			// The flags stopped being read at --bogus, before --no-color: it still counts.
			{"--no-color after a bad flag", []string{"config", "list", "--bogus", "--no-color"}, true,
				"agentbell: unknown flag --bogus (E_USAGE)\nRun 'agentbell help config' for its usage.\n"},
		} {
			var s streams
			env := testEnv(&s, "")
			colourOn(&env, false, c.colour) // stdout piped: the colour of stderr is its own
			if code := cli.Run(t.Context(), nil, c.args, env); code != 2 || s.stderr.String() != c.want || s.stdout.Len() != 0 {
				t.Errorf("%s: exit %d, stdout %q, stderr %q; want exit 2 and stderr %q", c.name, code, s.stdout.String(), s.stderr.String(), c.want)
			}
		}
	})
}

func TestConfirmLook(t *testing.T) {
	t.Run("SPEC-001-AC-56 a question starts with a cyan ? on a terminal with colour", func(t *testing.T) {
		for _, c := range []struct {
			colour bool
			want   string
		}{
			{true, cyan("?") + " Apply? [y/N] "},
			{false, "? Apply? [y/N] "},
		} {
			yes := false
			ask := cli.Command{Name: "apply", Run: func(_ context.Context, env cli.Env, _ []string) error {
				var err error
				yes, err = env.Confirm("Apply?", "--yes")
				return err
			}}
			var s streams
			env := testEnv(&s, "y\n")
			env.Terminal = platform.TerminalRaw
			colourOn(&env, false, c.colour)
			if code := cli.Run(context.Background(), []cli.Command{ask}, []string{"apply"}, env); code != 0 || !yes || s.stderr.String() != c.want {
				t.Errorf("colour %v: exit %d, yes %v, stderr %q; want exit 0, yes and stderr %q", c.colour, code, yes, s.stderr.String(), c.want)
			}
		}
	})
}

func TestConfigListLook(t *testing.T) {
	t.Run("config list on a terminal: the From of the file bold, defaults dim, a problem red (D15)", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(file, []byte(`{"sound": {"default": "bell"}, "cooldownSeconds": "soon"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		var s streams
		env := testEnv(&s, "")
		env.Getenv = func(name string) string {
			if name == "AGENTBELL_CONFIG" {
				return file
			}
			return ""
		}
		colourOn(&env, true, true)
		if code := cli.Run(t.Context(), nil, []string{"config", "list"}, env); code != 0 {
			t.Fatalf("exit %d, stderr %q", code, s.stderr.String())
		}
		out := s.stdout.String()
		for _, want := range []string{
			"│ Setting                     │ Value           │ From        │\n",
			"│ sound.default               │ bell            │ " + bold("config file") + " │\n",
			"│ sound.enabled               │ true            │ " + dim("default") + "     │\n",
			"\x1b[31m✗\x1b[0m cooldownSeconds  ",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("stdout:\n%s\nwant it to hold %q", out, want)
			}
		}

		// A file that can't be read at all: its problem names the file where a key would be.
		if err := os.WriteFile(file, []byte(`{ "sound": `), 0o600); err != nil {
			t.Fatal(err)
		}
		s = streams{}
		colourOn(&env, false, false)
		if code := cli.Run(t.Context(), nil, []string{"config", "list"}, env); code != 0 {
			t.Fatalf("exit %d, stderr %q", code, s.stderr.String())
		}
		want := "╰─────────────────────────────┴─────────────────┴─────────╯\n✗ " + file + "  the file is not valid JSON at line 1, column 12; using the defaults (E_CONFIG_PARSE)\n"
		if out := s.stdout.String(); !strings.HasSuffix(out, want) {
			t.Errorf("stdout:\n%s\nwant it to end with %q", out, want)
		}
	})
}

// SPDX-License-Identifier: MIT

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// commandLine is one entry of the command list: two spaces, the name, two or more spaces, the summary.
var commandLine = regexp.MustCompile(`^  (\S+) {2,}(\S.*)$`)

// usageLine is the short help's usage line.
const usageLine = "Usage: agentbell <command> [flags] [arguments]"

// listedCommands reads the command lists of the short help, under their group headings, into
// name → summary.
func listedCommands(help string) map[string]string {
	listed := map[string]string{}
	_, lists, _ := strings.Cut(help, usageLine+"\n")
	for _, line := range strings.Split(lists, "\n") {
		if m := commandLine.FindStringSubmatch(line); m != nil {
			listed[m[1]] = m[2]
		}
	}
	return listed
}

func TestShortHelp(t *testing.T) {
	t.Run("SPEC-001-AC-01 agentbell with no arguments lists every command", func(t *testing.T) {
		r := run(t, agentbell)

		if r.code != 0 || r.stderr != "" {
			t.Fatalf("got exit %d, stderr %q; want exit 0 and no stderr", r.code, r.stderr)
		}
		if !strings.Contains(r.stdout, "\n"+usageLine+"\n") {
			t.Errorf("stdout %q has no usage line", r.stdout)
		}
		listed := listedCommands(r.stdout)
		commands := []string{"notify", "test", "mute", "unmute", "phone", "tray", "go", "setup", "uninstall", "status", "run", "doctor", "update", "config", "help", "version"}
		for _, name := range commands {
			if listed[name] == "" {
				t.Errorf("command %q is not listed with a summary", name)
			}
		}
		// The internal command of the background alert process is Hidden.
		if len(listed) != len(commands) || strings.Contains(r.stdout, "_alert") {
			t.Errorf("listed commands %v, in %q; want exactly %q", listed, r.stdout, commands)
		}
	})
}

func TestCommandHelp(t *testing.T) {
	t.Run("SPEC-001-AC-02 help for one command, and for an unknown one", func(t *testing.T) {
		// notify is among them: asking for its help is the one time a Silent command prints.
		for _, cmd := range []string{"version", "help", "notify"} {
			var first string
			for _, args := range [][]string{{"help", cmd}, {cmd, "--help"}, {cmd, "-h"}} {
				r := run(t, agentbell, args...)
				if r.code != 0 || r.stderr != "" {
					t.Errorf("%v: got exit %d, stderr %q; want exit 0, no stderr", args, r.code, r.stderr)
				}
				if !strings.HasPrefix(r.stdout, "Usage: agentbell "+cmd) {
					t.Errorf("%v: stdout %q does not start with the %s command's usage line", args, r.stdout, cmd)
				}
				if first == "" {
					first = r.stdout
				} else if r.stdout != first {
					t.Errorf("%v: printed %q; want the same text as 'help %s'", args, r.stdout, cmd)
				}
			}
		}

		// A Hidden command (the internal _alert) has no help: for the user it doesn't exist.
		for _, name := range []string{"nosuch", "_alert"} {
			r := run(t, agentbell, "help", name)
			if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "(E_USAGE)") || !strings.Contains(r.stderr, `"`+name+`"`) {
				t.Errorf("help %s: got exit %d, stdout %q, stderr %q; want exit 2 and an E_USAGE message naming it", name, r.code, r.stdout, r.stderr)
			}
		}

		// An extra argument is a usage error too (SPEC-001 §4.2 E_USAGE), never silently ignored.
		for _, args := range [][]string{{"help", "version", "extra"}, {"version", "extra"}, {"version", "extra", "--json"}} {
			r := run(t, agentbell, args...)
			if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "(E_USAGE)") || !strings.Contains(r.stderr, `"extra"`) {
				t.Errorf("%v: got exit %d, stdout %q, stderr %q; want exit 2 and an E_USAGE message naming \"extra\"", args, r.code, r.stdout, r.stderr)
			}
		}
	})
}

func TestUsageErrors(t *testing.T) {
	t.Run("SPEC-001-AC-03 an unknown command or flag is a usage error that says what was meant", func(t *testing.T) {
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{"confg", "list"}, "agentbell: unknown command \"confg\"; did you mean \"config\"? (E_USAGE)\nRun 'agentbell help' to see the commands.\n"},
			{[]string{"config", "list", "--bogus"}, "agentbell: unknown flag --bogus (E_USAGE)\nRun 'agentbell help config' for its usage.\n"},
			{[]string{"config", "lst"}, "agentbell: unknown config command \"lst\"; did you mean \"list\"? (E_USAGE)\nRun 'agentbell help config' for its usage.\n"},
			{[]string{"nothing-like-it"}, "agentbell: unknown command \"nothing-like-it\" (E_USAGE)\nRun 'agentbell help' to see the commands.\n"},
		} {
			r := run(t, agentbell, tc.args...)
			if r.code != 2 || r.stdout != "" || r.stderr != tc.want {
				t.Errorf("%v: exit %d, stdout %q, stderr %q; want exit 2 and stderr %q", tc.args, r.code, r.stdout, r.stderr, tc.want)
			}
		}
	})
}

func TestFlagOrder(t *testing.T) {
	t.Run("SPEC-001-AC-05 flags may come before or after arguments, and -- ends the flags", func(t *testing.T) {
		home := t.TempDir()
		var first result
		for i, args := range [][]string{
			{"config", "get", "--json", "sound.enabled"},
			{"config", "get", "sound.enabled", "--json"},
			{"config", "--json", "get", "sound.enabled"},
			{"--verbose", "config", "get", "sound.enabled"},
		} {
			r := runIn(t, isolatedEnv(home), agentbell, args...)
			if r.code != 0 || r.stdout != "true\n" || r.stderr != "" {
				t.Errorf("%v: exit %d, stdout %q, stderr %q; want exit 0 and stdout \"true\\n\"", args, r.code, r.stdout, r.stderr)
			}
			if i == 0 {
				first = r
			} else if r != first {
				t.Errorf("%v gave %+v; want the same as with the flag first: %+v", args, r, first)
			}
		}

		// After "--", a word that looks like a flag is an argument: here, a key that doesn't exist.
		r := runIn(t, isolatedEnv(home), agentbell, "config", "get", "--", "--not-a-flag")
		if r.code != 2 || !strings.HasPrefix(r.stderr, "agentbell: unknown key \"--not-a-flag\" (E_CONFIG_KEY)\n") {
			t.Errorf("config get -- --not-a-flag: exit %d, stderr %q; want --not-a-flag taken as the key (E_CONFIG_KEY)", r.code, r.stderr)
		}
	})
}

func TestOutputRules(t *testing.T) {
	t.Run("SPEC-001-AC-09 with --json, stdout is exactly one JSON document", func(t *testing.T) {
		environ, file := configIn(t.TempDir())
		writeFile(t, file, `{"colour": 1}`) // an unknown key: a problem to tell the user about
		for _, args := range [][]string{{"version", "--json"}, {"config", "list", "--json"}, {"doctor", "--json"}} {
			r := runIn(t, environ, agentbell, args...)
			dec := json.NewDecoder(strings.NewReader(r.stdout))
			var doc map[string]any
			if err := dec.Decode(&doc); err != nil || dec.More() || doc["schemaVersion"] != 1.0 || r.code != 0 {
				t.Errorf("%v: exit %d, stdout %q (%v); want exactly one JSON document with schemaVersion 1", args, r.code, r.stdout, err)
			}
			if !strings.HasPrefix(r.stdout, "{") || !strings.HasSuffix(r.stdout, "}\n") || strings.Count(r.stdout, "\n") != 1 {
				t.Errorf("%v: stdout %q; want the document on one line, with nothing before or after it", args, r.stdout)
			}
		}
		// The problem is in the document, where a script can read it.
		if l := list(t, environ); l.problems() != `"colour" E_CONFIG_KEY` {
			t.Errorf("config list --json: problems %s; want the unknown key", l.problems())
		}
	})

	t.Run("SPEC-001-AC-10 no colour codes with NO_COLOR, with --no-color, or when stdout is not a terminal", func(t *testing.T) {
		environ, file := configIn(t.TempDir())
		// Problems are what colour would mark. A key and a value of the file that hold an ESC
		// byte themselves must not put one on the screen either.
		writeFile(t, file, `{"colour": 1, "cooldownSeconds": 99, "\u001b[31mred": 1, "agents": {"codex": {"muted": "\u001b[31m"}}}`)
		for _, tc := range []struct {
			name    string
			environ []string
			args    []string
		}{
			{"stdout is not a terminal", environ, nil},
			{"stdout is not a terminal", environ, []string{"config", "list"}},
			{"stdout is not a terminal", environ, []string{"doctor"}},
			{"NO_COLOR=1", with(environ, map[string]string{"NO_COLOR": "1"}), nil},
			{"NO_COLOR=1", with(environ, map[string]string{"NO_COLOR": "1"}), []string{"config", "list"}},
			{"NO_COLOR=1", with(environ, map[string]string{"NO_COLOR": "1"}), []string{"doctor"}},
			{"--no-color", environ, []string{"--no-color"}},
			{"--no-color", environ, []string{"config", "list", "--no-color"}},
			{"--no-color", environ, []string{"--no-color", "config", "list"}},
			{"--no-color", environ, []string{"--no-color=true", "config", "list"}},
			{"--no-color", environ, []string{"doctor", "--no-color"}},
		} {
			r := runIn(t, tc.environ, agentbell, tc.args...)
			if r.code != 0 || r.stdout == "" || strings.ContainsRune(r.stdout+r.stderr, '\x1b') {
				t.Errorf("%s, agentbell %v: exit %d, stdout %q, stderr %q; want exit 0, some output, and no ESC byte", tc.name, tc.args, r.code, r.stdout, r.stderr)
			}
		}
	})

	t.Run("SPEC-001-AC-31 a reader that closes stdout early is not an error", func(t *testing.T) {
		// Enough settings to fill any pipe: agentbell is still writing when its reader goes away.
		environ, file := configIn(t.TempDir())
		var settings strings.Builder
		settings.WriteString(`{"agents": {"agent-0": {"muted": true}`)
		for i := 1; i < 20000; i++ {
			fmt.Fprintf(&settings, `, "agent-%d": {"muted": true}`, i)
		}
		settings.WriteString("}}")
		writeFile(t, file, settings.String())

		for _, args := range [][]string{{"config", "list"}, {"config", "list", "--json"}} {
			ctx, cancel := context.WithTimeout(t.Context(), runTimeout)
			cmd := exec.CommandContext(ctx, agentbell, args...)
			cmd.Env = environ
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			if _, err := io.ReadFull(stdout, make([]byte, 1)); err != nil {
				t.Errorf("%v printed nothing: %v", args, err)
			}
			_ = stdout.Close() // like `| head -c 1`
			err = cmd.Wait()
			cancel()
			if err != nil || strings.Contains(stderr.String(), "panic") || strings.Contains(stderr.String(), "goroutine") {
				t.Errorf("%v with its stdout closed after one byte: %v, stderr %q; want exit 0 and no panic text", args, err, stderr.String())
			}
		}
	})
}

func TestVersion(t *testing.T) {
	t.Run("SPEC-001-AC-04 version prints the build information injected at link time", func(t *testing.T) {
		if os.Getenv(prebuiltVar) != "" {
			t.Skip("needs the Go toolchain to build with -ldflags")
		}
		bin, err := build(t.Context(), t.TempDir(), "-X main.version=1.2.3 -X main.commit=abc1234 -X main.date=2026-12-08")
		if err != nil {
			t.Fatal(err)
		}
		osArch := runtime.GOOS + "/" + runtime.GOARCH

		for _, args := range [][]string{{"version"}, {"--version"}} {
			r := run(t, bin, args...)
			want := "agentbell 1.2.3 (abc1234, 2026-12-08, " + osArch + ")\n"
			if r.code != 0 || r.stdout != want || r.stderr != "" {
				t.Errorf("%v: got exit %d, stdout %q, stderr %q; want exit 0, stdout %q", args, r.code, r.stdout, r.stderr, want)
			}
		}

		r := run(t, bin, "version", "--json")
		wantJSON := `{"schemaVersion":1,"version":"1.2.3","commit":"abc1234","date":"2026-12-08","os":"` + runtime.GOOS + `","arch":"` + runtime.GOARCH + `"}` + "\n"
		if r.code != 0 || r.stdout != wantJSON || r.stderr != "" {
			t.Errorf("version --json: got exit %d, stdout %q, stderr %q; want stdout %q", r.code, r.stdout, r.stderr, wantJSON)
		}

		r = run(t, agentbell, "version")
		wantDev := "agentbell dev (unknown, unknown, " + osArch + ")\n"
		if r.code != 0 || r.stdout != wantDev {
			t.Errorf("version without -X: got exit %d, stdout %q; want %q", r.code, r.stdout, wantDev)
		}
	})
}

// SPDX-License-Identifier: MIT

package e2e

import (
	"os"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// commandLine is one entry of the command list: two spaces, the name, two or more spaces, the summary.
var commandLine = regexp.MustCompile(`^  (\S+) {2,}(\S.*)$`)

// listedCommands reads the command list of the short help into name → summary.
func listedCommands(help string) map[string]string {
	listed := map[string]string{}
	inList := false
	for _, line := range strings.Split(help, "\n") {
		switch {
		case line == "Commands:":
			inList = true
		case inList && line == "":
			inList = false
		case inList:
			if m := commandLine.FindStringSubmatch(line); m != nil {
				listed[m[1]] = m[2]
			}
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
		if first, _, _ := strings.Cut(r.stdout, "\n"); first != "Usage: agentbell <command> [flags] [arguments]" {
			t.Errorf("first line %q is not the usage line", first)
		}
		listed := listedCommands(r.stdout)
		for _, name := range []string{"notify", "test", "help", "version"} {
			if listed[name] == "" {
				t.Errorf("command %q is not listed with a summary", name)
			}
		}
		// The internal command of the background alert process is Hidden.
		if len(listed) != 4 || strings.Contains(r.stdout, "_alert") {
			t.Errorf("listed commands %v, in %q; want exactly notify, test, help and version", listed, r.stdout)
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

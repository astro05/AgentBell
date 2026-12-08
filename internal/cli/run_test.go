// SPDX-License-Identifier: MIT

package cli_test

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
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
	})
}

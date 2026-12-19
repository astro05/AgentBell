// SPDX-License-Identifier: MIT

package cli_test

import (
	"context"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
)

func TestAsk(t *testing.T) {
	t.Run("SPEC-001-AC-65 Ask: Enter or y is yes, n is no, another answer is asked once more, and no terminal is yes", func(t *testing.T) {
		for _, c := range []struct {
			terminal platform.TerminalMode
			stdin    string
			want     bool
			asked    int
		}{
			{platform.TerminalLine, "\n", true, 1},
			{platform.TerminalLine, "y\n", true, 1},
			{platform.TerminalLine, "YES\n", true, 1},
			{platform.TerminalLine, "n\n", false, 1},
			{platform.TerminalLine, " No \n", false, 1},
			{platform.TerminalLine, "maybe\nn\n", false, 2},
			{platform.TerminalLine, "maybe\nlater\n", true, 2},
			{platform.TerminalNone, "n\n", true, 0},
		} {
			var got bool
			ask := cli.Command{Name: "ask", Run: func(_ context.Context, e cli.Env, _ []string) error {
				var err error
				got, err = e.Ask("Turn it on?")
				return err
			}}
			var s streams
			e := testEnv(&s, c.stdin)
			e.Terminal = c.terminal
			code := cli.Run(context.Background(), []cli.Command{ask}, []string{"ask"}, e)
			if code != 0 || got != c.want || strings.Count(s.stderr.String(), "? Turn it on? [Y/n] ") != c.asked {
				t.Errorf("terminal %v, stdin %q: exit %d, answer %v, stderr %q; want exit 0, %v, asked %d times", c.terminal, c.stdin, code, got, s.stderr.String(), c.want, c.asked)
			}
		}
	})
}

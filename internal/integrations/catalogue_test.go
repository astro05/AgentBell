// SPDX-License-Identifier: MIT

package integrations_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/integrations"
	"github.com/astro05/AgentBell/internal/setup"
)

func TestCatalogue(t *testing.T) {
	t.Run("SPEC-Integrations-001-AC-43 an Agent ID in another case is refused, with the right one named", func(t *testing.T) {
		home := t.TempDir()
		s := setup.New(setup.Deps{
			Integrations: integrations.All(),
			System:       func(cli.Env) setup.System { return system(home, nil) },
			Hook:         func(cli.Env, setup.System) setup.HookCommand { return setup.HookCommand{Exe: goldenExe} },
		})
		for _, command := range []string{"setup", "uninstall"} {
			var stdout, stderr bytes.Buffer
			exit := cli.Run(context.Background(), s.Commands(), []string{command, "--agents", "Claude-Code", "--yes"}, cli.Env{
				Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr,
				Getenv: func(string) string { return "" },
			})
			if exit != 2 || !strings.Contains(stderr.String(), `did you mean "claude-code"?`) || !strings.Contains(stderr.String(), "(E_USAGE)") || stdout.Len() != 0 {
				t.Errorf("%s --agents Claude-Code: exit %d, stdout %q, stderr %q; want 2, nothing, and E_USAGE suggesting claude-code", command, exit, stdout.String(), stderr.String())
			}
		}
	})
}

// SPDX-License-Identifier: MIT

package setup_test

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

func TestHookCommand(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-16 the Hook command names the agentbell that stays", func(t *testing.T) {
		const (
			running = "/opt/homebrew/Cellar/agentbell/1.2.3/bin/agentbell"
			link    = "/opt/homebrew/bin/agentbell"
		)
		linked := func(a, b string) bool { return a == link && b == running }
		onPath := func(name string) (string, error) {
			if name != "agentbell" {
				t.Errorf("looked on PATH for %q; want agentbell", name)
			}
			return link, nil
		}
		cmd := setup.NewHookCommand("windows", running, onPath, linked)
		if cmd.Exe != link {
			t.Errorf("with a link on PATH to the running program, Exe is %q; want the link %q", cmd.Exe, link)
		}
		if got, want := cmd.Argv("codex", ""), []string{link, "notify", "--agent", "codex"}; !slices.Equal(got, want) {
			t.Errorf("Argv without an Event is %q; want %q", got, want)
		}
		if got, want := cmd.Argv("codex", alert.EventDone), []string{link, "notify", "--agent", "codex", "--event", "done"}; !slices.Equal(got, want) {
			t.Errorf("Argv is %q; want %q", got, want)
		}
		if got, want := cmd.Line("codex", alert.EventWaiting), "agentbell notify --agent codex --event waiting"; got != want {
			t.Errorf("Line is %q; want %q", got, want)
		}

		// Not on PATH, or another agentbell is: the running program's own path.
		none := func(string) (string, error) { return "", fs.ErrNotExist }
		if cmd := setup.NewHookCommand("windows", running, none, linked); cmd.Exe != running {
			t.Errorf("with no agentbell on PATH, Exe is %q; want %q", cmd.Exe, running)
		}
		other := func(string) (string, error) { return "/usr/local/bin/agentbell", nil }
		cmd = setup.NewHookCommand("windows", running, other, linked)
		if cmd.Exe != running {
			t.Errorf("with another agentbell on PATH, Exe is %q; want %q", cmd.Exe, running)
		}
		if got, want := cmd.Line("codex", ""), "agentbell notify --agent codex"; got != want {
			t.Errorf("Line without an Event is %q; want %q: the line form never has a path", got, want)
		}
	})
	t.Run("SPEC-Setup-001-AC-60 a shell-line Hook by path needs no PATH", func(t *testing.T) {
		const want = " notify --agent codex --event waiting"
		for _, c := range []struct {
			exe    string
			byPath bool
			line   string
		}{
			{"/home/u/.local/bin/agentbell", true, "/home/u/.local/bin/agentbell" + want},
			{"/Users/Jo Sé/bin/agentbell", true, "'/Users/Jo Sé/bin/agentbell'" + want},
			{"/home/o'neil/bin/agentbell", true, "agentbell" + want},
			{"/home/u/.local/bin/agentbell", false, "agentbell" + want},
		} {
			cmd := setup.HookCommand{Exe: c.exe, ByPath: c.byPath}
			line := cmd.Line("codex", alert.EventWaiting)
			if line != c.line {
				t.Errorf("Exe %q, ByPath %v: Line is %q; want %q", c.exe, c.byPath, line, c.line)
			}
			if got, want := cmd.Argv("codex", alert.EventWaiting), []string{c.exe, "notify", "--agent", "codex", "--event", "waiting"}; !slices.Equal(got, want) {
				t.Errorf("Exe %q: Argv is %q; want %q", c.exe, got, want)
			}
			if !edit.IsHookLine(line, "codex") || edit.IsHookLine(line, "claude-code") {
				t.Errorf("%q is codex's Hook: IsHookLine says %v for codex and %v for claude-code; want true and false",
					line, edit.IsHookLine(line, "codex"), edit.IsHookLine(line, "claude-code"))
			}
		}
	})

	t.Run("SPEC-Setup-001-AC-61 only Windows calls agentbell by name", func(t *testing.T) {
		const running = "/home/u/.local/bin/agentbell"
		onPath := func(string) (string, error) { return running, nil }
		same := func(a, b string) bool { return a == b }
		for goos, byPath := range map[string]bool{"linux": true, "darwin": true, "windows": false} {
			cmd := setup.NewHookCommand(goos, running, onPath, same)
			if cmd.ByPath != byPath || cmd.Exe != running {
				t.Errorf("%s: ByPath %v, Exe %q; want %v and %q", goos, cmd.ByPath, cmd.Exe, byPath, running)
			}
		}
	})
}

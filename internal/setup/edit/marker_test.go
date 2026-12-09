// SPDX-License-Identifier: MIT

package edit_test

import (
	"testing"

	"github.com/astro05/AgentBell/internal/setup/edit"
)

// A line that does more than call AgentBell is the user's own.
var compoundLines = []string{
	`agentbell notify --agent codex; say done`,
	`agentbell notify --agent codex && say done`,
	`agentbell notify --agent codex | tee log`,
	`agentbell notify --agent codex > /tmp/log`,
	"agentbell notify --agent codex\nsay done",
}

func TestMarker(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-15 AgentBell knows its own Hook commands, and only those", func(t *testing.T) {
		for _, tc := range []struct {
			line string
			argv []string
			want bool
		}{
			{`agentbell notify --agent codex`, []string{"agentbell", "notify", "--agent", "codex"}, true},
			{`"C:\Program Files\agentbell\agentbell.exe" notify --agent codex`,
				[]string{`C:\Program Files\agentbell\agentbell.exe`, "notify", "--agent", "codex"}, true},
			{`& 'C:\Users\José Núñez\agentbell.exe' notify --agent codex`,
				[]string{`C:\Users\José Núñez\agentbell.exe`, "notify", "--agent", "codex"}, true},
			{`/usr/local/bin/agentbell notify --event done --agent codex`,
				[]string{"/usr/local/bin/agentbell", "notify", "--event", "done", "--agent", "codex"}, true},
			{`agentbell notify --agent codex-x`, []string{"agentbell", "notify", "--agent", "codex-x"}, false},
			{`myagentbell notify --agent codex`, []string{"myagentbell", "notify", "--agent", "codex"}, false},
			{`echo agentbell notify --agent codex`, []string{"echo", "agentbell", "notify", "--agent", "codex"}, false},
			{`agentbell test --agent codex`, []string{"agentbell", "test", "--agent", "codex"}, false},
			// Beyond the AC's table: the edges of the same rule.
			{`  agentbell   notify  --agent=codex  `, []string{"agentbell", "notify", "--agent=codex"}, true},
			{`AgentBell.EXE notify --agent codex`, []string{"AgentBell.EXE", "notify", "--agent", "codex"}, true},
			{`agentbell notify --agent`, []string{"agentbell", "notify", "--agent"}, false},
			{`agentbell notify`, []string{"agentbell", "notify"}, false},
			{`"agentbell notify --agent codex`, []string{"agentbell"}, false},
			{`"agentbell"x notify --agent codex`, []string{`agentbell"x`, "notify", "--agent", "codex"}, false},
			{``, nil, false},
			{"agentbell\tnotify\t--agent codex", []string{"agentbell", "notify", "--agent", "codex"}, true},
			{`"C:\Program Files (x86)\agentbell\agentbell.exe" notify --agent codex`,
				[]string{`C:\Program Files (x86)\agentbell\agentbell.exe`, "notify", "--agent", "codex"}, true},
		} {
			if tc.line == "" {
				for _, line := range compoundLines {
					if edit.IsHookLine(line, "codex") {
						t.Errorf("IsHookLine(%q, codex) is true; want a line with more than AgentBell's command left alone", line)
					}
				}
			}
			if got := edit.IsHookLine(tc.line, "codex"); got != tc.want {
				t.Errorf("IsHookLine(%q, codex) = %v; want %v", tc.line, got, tc.want)
			}
			if got := edit.IsHookArgv(tc.argv, "codex"); got != tc.want {
				t.Errorf("IsHookArgv(%q, codex) = %v; want %v", tc.argv, got, tc.want)
			}
		}
	})
}

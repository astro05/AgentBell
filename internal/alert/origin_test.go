// SPDX-License-Identifier: MIT

package alert_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/platform"
)

// env is an environment that holds vars and nothing else.
func env(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

func TestTerminalApp(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-44 the terminal app is the first row of the table the environment matches", func(t *testing.T) {
		// One case per row of §3.1 "Terminal apps", alone.
		rows := []struct {
			variable, value, terminal string
		}{
			{"TERM_PROGRAM", "tmux", "tmux"},
			{"TMUX", "/tmp/tmux-1000/default,123,0", "tmux"},
			{"TERM_PROGRAM", "vscode", "VS Code"},
			{"TERMINAL_EMULATOR", "JetBrains-JediTerm", "JetBrains"},
			{"TERM_PROGRAM", "iTerm.app", "iTerm"},
			{"TERM_PROGRAM", "Apple_Terminal", "Terminal"},
			{"TERM_PROGRAM", "WezTerm", "WezTerm"},
			{"TERM_PROGRAM", "ghostty", "Ghostty"},
			{"TERM_PROGRAM", "WarpTerminal", "Warp"},
			{"KITTY_WINDOW_ID", "1", "kitty"},
			{"ALACRITTY_WINDOW_ID", "94371843", "Alacritty"},
			{"KONSOLE_VERSION", "230804", "Konsole"},
			{"WT_SESSION", "a5d1e5a2-8f0b-4c1e-9d3e-1f2a3b4c5d6e", "Windows Terminal"},
		}
		names := map[string]bool{}
		for _, r := range rows {
			names[r.terminal] = true
			if got := alert.TerminalApp(env(map[string]string{r.variable: r.value})); got != r.terminal {
				t.Errorf("%s=%s: TerminalApp = %q; want %q", r.variable, r.value, got, r.terminal)
			}
		}

		// Apps started from inside another, and values the table doesn't name (EC-35, EC-36).
		for _, tc := range []struct {
			what string
			vars map[string]string
			want string
		}{
			{"VS Code started from Windows Terminal", map[string]string{"TERM_PROGRAM": "vscode", "WT_SESSION": "x"}, "VS Code"},
			{"tmux inside VS Code", map[string]string{"TERM_PROGRAM": "tmux", "TMUX": "x", "VSCODE_PID": "1"}, "tmux"},
			{"an unknown TERM_PROGRAM in Windows Terminal", map[string]string{"TERM_PROGRAM": "SomethingElse", "WT_SESSION": "x"}, "Windows Terminal"},
			{"an unknown TERM_PROGRAM alone", map[string]string{"TERM_PROGRAM": "SomethingElse"}, ""},
			{"a value in another case", map[string]string{"TERM_PROGRAM": "VSCode"}, ""},
			{"nothing", nil, ""},
		} {
			if got := alert.TerminalApp(env(tc.vars)); got != tc.want {
				t.Errorf("%s: TerminalApp = %q; want %q", tc.what, got, tc.want)
			}
		}

		// IsTerminalApp: exactly the 12 names of the table.
		if len(names) != 12 {
			t.Fatalf("the table has %d names; want 12", len(names))
		}
		for name := range names {
			if !alert.IsTerminalApp(name) {
				t.Errorf("IsTerminalApp(%q) = false; want true", name)
			}
		}
		for _, name := range []string{"", "Foo", "vscode", "vs code", "VS Code "} {
			if alert.IsTerminalApp(name) {
				t.Errorf("IsTerminalApp(%q) = true; want false", name)
			}
		}

		// notify hands the terminal to the background process.
		got := machine{config: notificationsOn, vars: map[string]string{"TERM_PROGRAM": "tmux"}}.run(t, "notify")
		if len(got.started) != 1 || !slices.Equal(originFlags(got.started[0]), []string{"--terminal", "tmux"}) {
			t.Errorf("notify in tmux started %q; want one _alert with --terminal tmux", got.started)
		}
	})
}

func TestApps(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-71 the app is the nearest program of the Apps table above the Agent", func(t *testing.T) {
		for _, tc := range []struct {
			what   string
			chain  []string // notify's ancestors, parent first
			agent  int      // the Agent's place in the chain; -1: a process that isn't in it
			want   string
			parent bool
		}{
			{"Windows: the Agent's parent is VS Code", []string{"cmd.exe", "claude.exe", "Code.exe", "explorer.exe"}, 1, "VS Code", true},
			{"Windows: Cursor", []string{"cursor-agent.exe", "Cursor.exe"}, 0, "Cursor", true},
			{"Windows: Antigravity", []string{"node.exe", "Antigravity.exe"}, 0, "Antigravity", true},
			{"Windows: the Claude desktop app above Claude Code: never the parent", []string{"bash.exe", "claude.exe", "Claude.exe"}, 1, "Claude", false},
			{"macOS: an app's helper process", []string{"zsh", "node", "Cursor Helper (Plugin)", "Cursor"}, 1, "Cursor", true},
			{"macOS: VS Code's helper", []string{"claude", "Code Helper (Plugin)", "Electron"}, 0, "VS Code", true},
			{"macOS: VS Code Insiders", []string{"claude", "Code - Insiders Helper (Plugin)"}, 0, "VS Code Insiders", true},
			{"Linux: a terminal inside Cursor", []string{"node", "bash", "cursor"}, 0, "Cursor", false},
			{"Linux: Kiro", []string{"kiro-cli", "kiro"}, 0, "Kiro", true},
			{"Linux: VS Code Insiders", []string{"claude", "code-insiders"}, 0, "VS Code Insiders", true},
			{"a JetBrains IDE", []string{"claude.exe", "idea64.exe"}, 0, "JetBrains", true},
			{"the nearest of two", []string{"claude", "code", "bash", "cursor"}, 0, "VS Code", true},
			{"Claude Code in a terminal: its own program is no app", []string{"bash", "claude", "zsh", "wezterm-gui"}, 1, "", false},
			{"an app below the Agent doesn't count", []string{"code", "claude", "zsh"}, 1, "", false},
			{"the Agent isn't in the chain: the whole chain", []string{"pwsh.exe", "Code.exe"}, -1, "VS Code", false},
			{"programs the table doesn't name", []string{"node", "SomeApp.exe", "explorer.exe"}, 0, "", false},
			{"no chain", nil, -1, "", false},
		} {
			var chain []platform.Proc
			for i, exe := range tc.chain {
				chain = append(chain, platform.Proc{PID: 101 + i, Exe: exe})
			}
			agent := platform.Proc{PID: 999, Exe: "elsewhere"}
			if tc.agent >= 0 {
				agent = chain[tc.agent]
			}
			if name, parent := alert.App(chain, agent); name != tc.want || parent != tc.parent {
				t.Errorf("%s: App = %q, %v; want %q, %v", tc.what, name, parent, tc.want, tc.parent)
			}
		}
		// No Agent process found: the whole chain, and no parent.
		if name, parent := alert.App([]platform.Proc{{PID: 5, Exe: "Cursor.exe"}}, platform.Proc{}); name != "Cursor" || parent {
			t.Errorf("without an Agent process: App = %q, %v; want Cursor, false", name, parent)
		}

		for _, name := range []string{"VS Code", "VS Code Insiders", "Cursor", "Windsurf", "Antigravity", "Kiro", "Claude", "JetBrains"} {
			if !alert.IsApp(name) {
				t.Errorf("IsApp(%q) is false", name)
			}
		}
		for _, name := range []string{"", "Foo", "cursor", "Windows Terminal", "Cursor; rm -rf /"} {
			if alert.IsApp(name) {
				t.Errorf("IsApp(%q) is true", name)
			}
		}
	})
}

func TestOriginOfAnAlert(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-43 Dispatch hands the Origin of the Agent's folder to the background process, and logs none of it", func(t *testing.T) {
		abs := t.TempDir()
		work := filepath.Join(abs, "Work", "AgentBellKB")
		here := filepath.Join(abs, "cwd", "here")
		root := filepath.VolumeName(abs) + string(filepath.Separator)
		placeOf := func(folder string) string {
			sum := sha256.Sum256([]byte(filepath.Clean(folder)))
			return hex.EncodeToString(sum[:])[:8]
		}
		getwd := func() (string, error) { return here, nil }
		failing := func() (string, error) { return "", errors.New("gone") }

		for _, tc := range []struct {
			what   string
			folder string
			getwd  func() (string, error)
			want   []string // the Origin flags of _alert, in order
		}{
			{"an absolute folder", work, getwd, []string{"--project", "AgentBellKB", "--place", placeOf(work)}},
			{"no folder: the working folder", "", getwd, []string{"--project", "here", "--place", placeOf(here)}},
			{"a relative folder: the working folder", "proj", getwd, []string{"--project", "here", "--place", placeOf(here)}},
			{"a folder that doesn't exist", filepath.Join(abs, "gone", "proj"), getwd, []string{"--project", "proj", "--place", placeOf(filepath.Join(abs, "gone", "proj"))}},
			{"the root", root, getwd, nil},
			{"no folder, and the working folder can't be read", "", failing, nil},
		} {
			m := machine{
				mappers: []alert.EventMapper{&fakeMapper{id: "fake", name: "Fake", out: alert.Mapped{Event: alert.EventDone, Folder: tc.folder}}},
				config:  notificationsOn,
				getwd:   tc.getwd,
			}
			got := m.run(t, "notify", "--agent", "fake")
			got.silent(t, tc.what)
			if len(got.started) != 1 {
				t.Fatalf("%s: %d background processes started; want 1", tc.what, len(got.started))
			}
			if flags := originFlags(got.started[0]); !slices.Equal(flags, tc.want) {
				t.Errorf("%s: _alert got %q; want %q", tc.what, flags, tc.want)
			}
			for _, record := range got.log {
				for _, secret := range []string{"AgentBellKB", "here", "proj", abs} {
					if strings.Contains(record, secret) {
						t.Errorf("%s: the log record %q holds %q", tc.what, record, secret)
					}
				}
			}
		}

		// With notifications off, no Origin travels.
		m := machine{
			mappers: []alert.EventMapper{&fakeMapper{id: "fake", name: "Fake", out: alert.Mapped{Event: alert.EventDone, Folder: work}}},
			getwd:   getwd,
		}
		got := m.run(t, "notify", "--agent", "fake")
		if len(got.started) != 1 || originFlags(got.started[0]) != nil {
			t.Errorf("notifications off: started %q; want one _alert without the Origin", got.started)
		}
	})
}

// originFlags returns the --project, --terminal and --place flags of an _alert command line,
// with their values, in the order given.
func originFlags(args []string) []string {
	var flags []string
	for i := 0; i+1 < len(args); i++ {
		switch args[i] {
		case "--project", "--terminal", "--place":
			flags = append(flags, args[i], args[i+1])
			i++
		}
	}
	return flags
}

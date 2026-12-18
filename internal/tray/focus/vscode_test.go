// SPDX-License-Identifier: MIT

package focus

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/platform"
	"github.com/astro05/AgentBell/internal/tray/vscode"
)

func TestGoToVSCodeTerminal(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-35 the helper shows the VS Code terminal, then its window comes forward; else the window methods", func(t *testing.T) {
		answered := vscode.Answer{Shown: "terminal", Terminal: "bash", Window: "shop", Folder: "/home/ada/shop"}
		cases := []struct {
			name, goos, terminal string
			helper               bool
			answer               vscode.Answer
			err                  error
			level                Level
			method               string
			first                []string
		}{
			{"Windows, answered", "windows", "VS Code", true, answered, nil, LevelPane, "vscode-terminal",
				[]string{"native:editorWindow", "code", "/home/ada/shop"}},
			{"Windows, answered without a folder: the Session's", "windows", "VS Code", true, vscode.Answer{Shown: "terminal", Terminal: "bash"}, nil, LevelPane, "vscode-terminal",
				[]string{"native:editorWindow", "code", "/home/ada/shop"}},
			{"macOS, answered: code <the window's folder>", "darwin", "VS Code", true, vscode.Answer{Shown: "terminal", Folder: "/home/ada"}, nil, LevelPane, "vscode-terminal",
				[]string{"/fake/code", "/home/ada"}},
			{"no window answered: the editor's window", "windows", "VS Code", true, vscode.Answer{}, vscode.ErrNoAnswer, LevelWindow, "editor-window",
				[]string{"native:editorWindow", "code", "/home/ada/shop"}},
			{"no helper: not asked", "linux", "VS Code", false, answered, nil, LevelWindow, "editor-cli",
				[]string{"/fake/code", "/home/ada/shop"}},
			{"an editor's own Agent panel (no terminal): not asked", "windows", "", true, answered, nil, LevelWindow, "editor-window",
				[]string{"native:editorWindow", "code", "/home/ada/shop"}},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				f := &fakeMachine{fail: map[string]bool{"native:terminalTab": true, "native:terminalWindow": true, "native:consoleWindow": true}}
				sys := f.system(c.goos)
				var asked [][]int
				if c.helper {
					sys.VSCode = func(_ context.Context, r vscode.Request) (vscode.Answer, error) {
						asked = append(asked, r.PIDs)
						return c.answer, c.err
					}
				}
				r := sys.GoTo(t.Context(), session(c.terminal, nil, "/usr/share/code/Code.exe"))
				if r.Level != c.level || r.Method != c.method {
					t.Fatalf("got %s by %s (%s), want %s by %s", r.Level, r.Method, r.Reason, c.level, c.method)
				}
				wantAsked := c.helper && c.terminal == "VS Code"
				if wantAsked != (len(asked) == 1) || wantAsked && !slices.Equal(asked[0], []int{4242, 4241, 5000}) {
					t.Fatalf("asked %v, want asked %v with the chain", asked, wantAsked)
				}
				var first []string
				for _, call := range f.calls {
					if !slices.Contains([]string{"native:terminalTab", "native:terminalWindow", "native:consoleWindow"}, call[0]) {
						first = call
						break
					}
				}
				if !slices.Equal(first, c.first) {
					t.Fatalf("first call %q, want %q", first, c.first)
				}
			})
		}
	})
	t.Run("SPEC-Tray-001-AC-35 a helper that fails otherwise is a reason, and the window methods still run", func(t *testing.T) {
		f := &fakeMachine{}
		sys := f.system("windows")
		sys.VSCode = func(context.Context, vscode.Request) (vscode.Answer, error) {
			return vscode.Answer{}, errors.New("disk full")
		}
		if r := sys.GoTo(t.Context(), session("VS Code", nil, "/usr/share/code/Code.exe")); r.Method != "editor-window" {
			t.Fatalf("got %+v", r)
		}
	})
}

func TestGoToClaudePanel(t *testing.T) {
	const id = "b2129c42-d5f2-4764-83bf-8318d49f9324"
	panel := func(agent string) alert.Session {
		s := session("", nil, `C:\Program Files\Microsoft VS Code\Code.exe`, `C:\Program Files\Microsoft VS Code\Code.exe`)
		s.Agent = agent
		s.Focus.Agent = platform.Proc{PID: 18092, Exe: "claude.exe"}
		return s
	}
	t.Run("SPEC-Tray-001-AC-39 Claude Code in VS Code's panel: its session shown by the helper, then its window", func(t *testing.T) {
		cases := []struct {
			name, agent, session string
			answer               vscode.Answer
			err                  error
			level                Level
			method               string
			asked                bool
		}{
			{"shown", "claude-code", id, vscode.Answer{Shown: "claude", Folder: "/home/ada/shop"}, nil, LevelPane, "vscode-claude", true},
			{"the window, not the panel (no Claude Code command)", "claude-code", id, vscode.Answer{Folder: "/home/ada/shop"}, nil, LevelWindow, "vscode-claude", true},
			{"no window answers: the editor window", "claude-code", id, vscode.Answer{}, vscode.ErrNoAnswer, LevelWindow, "editor-window", true},
			{"no session known: not asked", "claude-code", "", vscode.Answer{}, nil, LevelWindow, "editor-window", false},
			{"another Agent: not asked", "codex", id, vscode.Answer{}, nil, LevelWindow, "editor-window", false},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				f := &fakeMachine{fail: map[string]bool{"native:terminalTab": true, "native:terminalWindow": true, "native:consoleWindow": true}}
				sys := f.system("windows")
				var asked []vscode.Request
				sys.VSCode = func(_ context.Context, r vscode.Request) (vscode.Answer, error) {
					asked = append(asked, r)
					return c.answer, c.err
				}
				var lookedUp []int
				sys.ClaudeSession = func(pid int) string { lookedUp = append(lookedUp, pid); return c.session }
				r := sys.GoTo(t.Context(), panel(c.agent))
				if r.Level != c.level || r.Method != c.method {
					t.Fatalf("got %s by %s (%s), want %s by %s", r.Level, r.Method, r.Reason, c.level, c.method)
				}
				if c.asked != (len(asked) == 1) {
					t.Fatalf("asked %v", asked)
				}
				if c.asked && (asked[0].ClaudeSession != id || !slices.Equal(asked[0].PIDs, []int{18092, 4241, 5000, 5001})) {
					t.Fatalf("asked %+v, want the chain and the session", asked[0])
				}
				if c.agent == "claude-code" && !slices.Equal(lookedUp, []int{18092}) {
					t.Fatalf("looked up %v, want the Agent's pid", lookedUp)
				}
				if c.level == LevelWindow && r.Hint != "opens the VS Code window, not the terminal tab" {
					t.Fatalf("hint %q", r.Hint)
				}
				if c.asked && c.err == nil && !slices.ContainsFunc(f.calls, func(call []string) bool {
					return slices.Equal(call, []string{"native:editorWindow", "code", "/home/ada/shop"})
				}) {
					t.Fatalf("the answered window wasn't brought forward: %q", f.calls)
				}
			})
		}
	})
	t.Run("SPEC-Tray-001-AC-39 Claude Code that VS Code started itself: its panel is tried before any console method", func(t *testing.T) {
		f := &fakeMachine{}
		sys := f.system("windows")
		sys.VSCode = func(context.Context, vscode.Request) (vscode.Answer, error) {
			f.record([]string{"helper"})
			return vscode.Answer{Shown: "claude", Folder: "/home/ada/shop"}, nil
		}
		sys.ClaudeSession = func(int) string { return id }
		s := panel("claude-code")
		s.Focus.Chain = append([]platform.Proc{s.Focus.Agent}, s.Focus.Chain[1:]...) // claude.exe, then Code.exe
		r := sys.GoTo(t.Context(), s)
		// The window of the Agent's folder comes forward first, then the helper is asked, and the
		// window isn't looked for again when the answer names the same folder.
		want := [][]string{{"native:editorWindow", "code", "/home/ada/shop"}, {"helper"}}
		if r.Method != "vscode-claude" || !slices.EqualFunc(f.calls, want, slices.Equal) {
			t.Fatalf("got %+v after %q; want %q", r, f.calls, want)
		}
	})
	t.Run("SPEC-Tray-001-AC-39 an answer that names another folder brings that window forward too", func(t *testing.T) {
		f := &fakeMachine{}
		sys := f.system("windows")
		sys.VSCode = func(context.Context, vscode.Request) (vscode.Answer, error) {
			f.record([]string{"helper"})
			return vscode.Answer{Shown: "claude", Folder: "/home/ada/other"}, nil
		}
		sys.ClaudeSession = func(int) string { return id }
		s := panel("claude-code")
		s.Focus.Chain = append([]platform.Proc{s.Focus.Agent}, s.Focus.Chain[1:]...)
		r := sys.GoTo(t.Context(), s)
		want := [][]string{{"native:editorWindow", "code", "/home/ada/shop"}, {"helper"}, {"native:editorWindow", "code", "/home/ada/other"}}
		if r.Level != LevelPane || !slices.EqualFunc(f.calls, want, slices.Equal) {
			t.Fatalf("got %+v after %q; want %q", r, f.calls, want)
		}
	})
}

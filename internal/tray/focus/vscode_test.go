// SPDX-License-Identifier: MIT

package focus

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/astro05/AgentBell/internal/tray/vscode"
)

func TestGoToVSCodeTerminal(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-35 the helper shows the VS Code terminal, then its window comes forward; else the window methods", func(t *testing.T) {
		answered := vscode.Answer{Terminal: "bash", Window: "shop", Folder: "/home/ada/shop"}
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
			{"Windows, answered without a folder: the Session's", "windows", "VS Code", true, vscode.Answer{Terminal: "bash"}, nil, LevelPane, "vscode-terminal",
				[]string{"native:editorWindow", "code", "/home/ada/shop"}},
			{"macOS, answered: code <the window's folder>", "darwin", "VS Code", true, vscode.Answer{Folder: "/home/ada"}, nil, LevelPane, "vscode-terminal",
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
					sys.VSCode = func(_ context.Context, pids []int) (vscode.Answer, error) {
						asked = append(asked, pids)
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
		sys.VSCode = func(context.Context, []int) (vscode.Answer, error) { return vscode.Answer{}, errors.New("disk full") }
		if r := sys.GoTo(t.Context(), session("VS Code", nil, "/usr/share/code/Code.exe")); r.Method != "editor-window" {
			t.Fatalf("got %+v", r)
		}
	})
}

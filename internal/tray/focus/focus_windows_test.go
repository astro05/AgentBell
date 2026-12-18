// SPDX-License-Identifier: MIT

package focus

import (
	"context"
	"slices"
	"testing"

	"golang.org/x/sys/windows"
)

// fakeUser32 is a desktop of windows: each has an owner pid and an executable, some minimised.
type fakeUser32 struct {
	console    map[int]windows.HWND // the console window of a pid, by AttachConsole
	windows    []windows.HWND       // front first
	owner      map[windows.HWND]int
	exe        map[int]string
	iconic     map[windows.HWND]bool
	restored   []windows.HWND
	foreground []windows.HWND
	class      map[windows.HWND]string
	title      map[windows.HWND]string
	terminal   map[int]windows.HWND // the Windows Terminal window hosting a pid's console
	tab        map[int]bool         // its tab is found
	selects    []int                // the pids whose tab was looked for
	order      []string             // "front" and "select", in the order they happened
}

func (f *fakeUser32) consoleOf(pid int) windows.HWND { return f.console[pid] }
func (f *fakeUser32) topWindows() []windows.HWND     { return f.windows }
func (f *fakeUser32) pidOf(h windows.HWND) int       { return f.owner[h] }
func (f *fakeUser32) isIconic(h windows.HWND) bool   { return f.iconic[h] }
func (f *fakeUser32) restore(h windows.HWND)         { f.restored = append(f.restored, h); f.iconic[h] = false }
func (f *fakeUser32) setForeground(h windows.HWND) bool {
	f.foreground = append(f.foreground, h)
	f.order = append(f.order, "front")
	return true
}
func (f *fakeUser32) exeOf(pid int) string          { return f.exe[pid] }
func (f *fakeUser32) classOf(h windows.HWND) string { return f.class[h] }
func (f *fakeUser32) titleOf(h windows.HWND) string { return f.title[h] }
func (f *fakeUser32) terminalOf(pid int, selectTab bool) (windows.HWND, bool) {
	if selectTab && f.terminal[pid] != 0 {
		f.selects = append(f.selects, pid)
		f.order = append(f.order, "select")
	}
	return f.terminal[pid], selectTab && f.tab[pid]
}

func TestGoToWindows(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-15 the minimised console window of the chain is restored and brought forward", func(t *testing.T) {
		s := session("", nil, `C:\Windows\System32\conhost.exe`)
		const console windows.HWND = 0x5a0
		for name, api := range map[string]*fakeUser32{
			"by AttachConsole": {console: map[int]windows.HWND{4241: console}, iconic: map[windows.HWND]bool{console: true}},
			"by its owner": {
				windows: []windows.HWND{0x100, console},
				owner:   map[windows.HWND]int{0x100: 1, console: 5000},
				iconic:  map[windows.HWND]bool{console: true},
				class:   map[windows.HWND]string{console: consoleClass},
			},
		} {
			t.Run(name, func(t *testing.T) {
				sys := System{GOOS: "windows", Getenv: func(string) string { return "" }, Native: nativeCalls{api: api}}
				r := sys.GoTo(t.Context(), s)
				if r.Level != LevelPane || r.Method != "console-window" {
					t.Fatalf("got %+v", r)
				}
				if len(api.restored) != 1 || api.restored[0] != console || len(api.foreground) != 1 || api.foreground[0] != console {
					t.Fatalf("restored %v, foreground %v", api.restored, api.foreground)
				}
			})
		}
	})
}

func TestGoToWindowsTerminal(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-34 Windows Terminal's own tab, else its window; an editor's Agent panel opens the editor", func(t *testing.T) {
		const wt windows.HWND = 0x700
		for _, c := range []struct {
			name     string
			terminal string
			tab      bool
			level    Level
			method   string
			hint     string
		}{
			{"WT_SESSION, the tab found", "Windows Terminal", true, LevelPane, "windows-terminal-tab", ""},
			{"handed over by Windows, the tab found", "", true, LevelPane, "windows-terminal-tab", ""},
			{"the tab not found", "", false, LevelWindow, "windows-terminal-window", "brings the window forward, not the tab"},
		} {
			t.Run(c.name, func(t *testing.T) {
				api := &fakeUser32{
					terminal: map[int]windows.HWND{4241: wt}, tab: map[int]bool{4241: c.tab},
					iconic: map[windows.HWND]bool{wt: true},
				}
				sys := System{GOOS: "windows", Getenv: func(string) string { return "" }, Native: nativeCalls{api: api}}
				r := sys.GoTo(t.Context(), session(c.terminal, nil, `C:\Windows\explorer.exe`))
				if r.Level != c.level || r.Method != c.method || r.Hint != c.hint {
					t.Fatalf("got %+v; want %s by %s, hint %q", r, c.level, c.method, c.hint)
				}
				// The window comes forward before its tab is looked for (Windows Terminal selects a
				// tab of a background window only after 2 s); the window method brings it forward
				// again when the tab isn't found.
				order := []string{"front", "select"}
				if !c.tab {
					order = append(order, "front")
				}
				if !slices.Equal(api.selects, []int{4241}) || !slices.Equal(api.restored, []windows.HWND{wt}) || !slices.Equal(api.order, order) || slices.ContainsFunc(api.foreground, func(h windows.HWND) bool { return h != wt }) {
					t.Fatalf("looked for the tab of %v, restored %v, foreground %v, order %v; want 4241, the window restored and in front first, %v", api.selects, api.restored, api.foreground, api.order, order)
				}
			})
		}

		t.Run("an editor's Agent panel: the window that names the project, never a new one", func(t *testing.T) {
			// claude.exe under Code.exe, no terminal; Code's windows aren't console windows.
			const front, shop, other windows.HWND = 0x900, 0x901, 0x902
			for _, c := range []struct {
				name    string
				windows []windows.HWND
				title   map[windows.HWND]string
				want    windows.HWND
				level   Level
				method  string
			}{
				{"by the project's name", []windows.HWND{front, shop},
					map[windows.HWND]string{front: "a.go - other - Visual Studio Code", shop: "● main.go - shop (Workspace) - Visual Studio Code"},
					shop, LevelWindow, "editor-window"},
				{"by a folder above it", []windows.HWND{front, shop},
					map[windows.HWND]string{front: "a.go - other - Visual Studio Code", shop: "main.go - ada - Visual Studio Code"},
					shop, LevelWindow, "editor-window"},
				{"the only window", []windows.HWND{other},
					map[windows.HWND]string{other: "plan.md - notes - Visual Studio Code"},
					other, LevelWindow, "editor-window"},
				{"none names it: the front one", []windows.HWND{front, other},
					map[windows.HWND]string{front: "a.go - x - Visual Studio Code", other: "b.go - y - Visual Studio Code"},
					front, LevelApp, "editor-app"},
			} {
				t.Run(c.name, func(t *testing.T) {
					api := &fakeUser32{
						windows: c.windows, title: c.title,
						owner: map[windows.HWND]int{front: 5001, shop: 5001, other: 5001},
						exe:   map[int]string{5001: `C:\VS Code\Code.exe`},
					}
					ran := 0
					sys := System{
						GOOS: "windows", Getenv: func(string) string { return "" }, Native: nativeCalls{api: api},
						LookPath: func(name string) (string, error) { return name, nil },
						Run:      func(context.Context, []string) (string, error) { ran++; return "", nil },
					}
					r := sys.GoTo(t.Context(), session("", nil, `C:\VS Code\Code.exe`, `C:\VS Code\Code.exe`))
					if r.Level != c.level || r.Method != c.method {
						t.Fatalf("got %+v; want %s by %s", r, c.level, c.method)
					}
					if !slices.Equal(api.foreground, []windows.HWND{c.want}) || ran != 0 {
						t.Fatalf("foreground %v, %d programs run; want %v and none", api.foreground, ran, c.want)
					}
				})
			}
		})
	})
}

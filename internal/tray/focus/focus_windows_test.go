// SPDX-License-Identifier: MIT

package focus

import (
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
}

func (f *fakeUser32) consoleOf(pid int) windows.HWND { return f.console[pid] }
func (f *fakeUser32) topWindows() []windows.HWND     { return f.windows }
func (f *fakeUser32) pidOf(h windows.HWND) int       { return f.owner[h] }
func (f *fakeUser32) isIconic(h windows.HWND) bool   { return f.iconic[h] }
func (f *fakeUser32) restore(h windows.HWND)         { f.restored = append(f.restored, h); f.iconic[h] = false }
func (f *fakeUser32) setForeground(h windows.HWND) bool {
	f.foreground = append(f.foreground, h)
	return true
}
func (f *fakeUser32) exeOf(pid int) string { return f.exe[pid] }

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

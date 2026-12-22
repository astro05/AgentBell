// SPDX-License-Identifier: MIT

package focus

import (
	"context"
	"errors"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/platform"
)

// fakeMachine is a System whose programs and native calls record what they get. A program whose
// name is in fail exits 1; with hang, every program runs until its deadline.
type fakeMachine struct {
	mu    sync.Mutex
	calls [][]string
	took  []time.Duration
	fail  map[string]bool
	hang  bool
	env   map[string]string
}

func (f *fakeMachine) system(goos string) System {
	return System{
		GOOS:   goos,
		Getenv: func(k string) string { return f.env[k] },
		LookPath: func(name string) (string, error) {
			if strings.HasPrefix(name, "/") {
				return name, nil
			}
			return "/fake/" + name, nil
		},
		Run: func(ctx context.Context, argv []string) (string, error) {
			start := time.Now()
			f.record(argv)
			defer func() {
				f.mu.Lock()
				f.took = append(f.took, time.Since(start))
				f.mu.Unlock()
			}()
			if f.hang {
				<-ctx.Done()
				return "", ctx.Err()
			}
			if f.fail[path.Base(argv[0])] {
				return "", errors.New(path.Base(argv[0]) + " exited with 1")
			}
			if path.Base(argv[0]) == "wmctrl" && slices.Equal(argv[1:], []string{"-lp"}) {
				return "0x04000007  0 4242 host Terminal\n", nil
			}
			return "", nil
		},
		Native: fakeNative{f},
	}
}

func (f *fakeMachine) record(argv []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, argv)
}

// fakeNative records the native calls as argv-like lists.
type fakeNative struct{ f *fakeMachine }

func (n fakeNative) call(argv ...string) error {
	n.f.record(argv)
	if n.f.fail[argv[0]] {
		return errors.New(argv[0] + " failed")
	}
	return nil
}

func (n fakeNative) consoleWindow(pids []int) error {
	return n.call("native:consoleWindow", fmtInts(pids))
}
func (n fakeNative) appWindow(exe string, pids []int) error {
	return n.call("native:appWindow", exe, fmtInts(pids))
}
func (n fakeNative) terminalTab(pids []int) error {
	return n.call("native:terminalTab", fmtInts(pids))
}
func (n fakeNative) terminalWindow(pids []int) error {
	return n.call("native:terminalWindow", fmtInts(pids))
}
func (n fakeNative) editorWindow(exe, folder string) error {
	return n.call("native:editorWindow", exe, folder)
}
func (n fakeNative) konsole(service, session string) error {
	return n.call("native:konsole", service, session)
}

func fmtInts(v []int) string {
	var s []string
	for _, i := range v {
		s = append(s, strconv.Itoa(i))
	}
	return strings.Join(s, ",")
}

// session is a Session of terminal, whose Agent is pid 4242 under a shell 4241 and chain.
func session(terminal string, ids map[string]string, chain ...string) alert.Session {
	s := alert.Session{Terminal: terminal, Folder: "/home/ada/shop"}
	s.Focus.Agent = platform.Proc{PID: 4242, Exe: "/usr/bin/node"}
	s.Focus.Chain = []platform.Proc{{PID: 4241, Exe: "/bin/bash"}}
	for i, exe := range chain {
		s.Focus.Chain = append(s.Focus.Chain, platform.Proc{PID: 5000 + i, Exe: exe})
	}
	s.Focus.IDs = ids
	return s
}

func TestGoTo(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-13 each method gets the Session's values as argv, falls through, and keeps its deadlines", func(t *testing.T) {
		x11 := map[string]string{"DISPLAY": ":0"}
		cases := []struct {
			name   string
			goos   string
			env    map[string]string
			s      alert.Session
			calls  [][]string
			level  Level
			method string
		}{
			{"console", "windows", nil, session("", nil),
				[][]string{{"native:terminalTab", "4242,4241"}}, LevelPane, "windows-terminal-tab"},
			{"Windows Terminal", "windows", nil, session("Windows Terminal", nil),
				[][]string{{"native:terminalTab", "4242,4241"}}, LevelPane, "windows-terminal-tab"},
			{"VS Code", "linux", nil, session("VS Code", nil, "/usr/share/cursor/cursor"),
				[][]string{{"/fake/cursor", "/home/ada/shop"}}, LevelWindow, "editor-cli"},
			{"JetBrains", "linux", nil, session("JetBrains", nil, "/opt/goland/bin/goland"),
				[][]string{{"/opt/goland/bin/goland", "/home/ada/shop"}}, LevelWindow, "jetbrains-launcher"},
			{"WezTerm", "darwin", nil, session("WezTerm", map[string]string{"WEZTERM_PANE": "7"}),
				[][]string{{"/fake/wezterm", "cli", "activate-pane", "--pane-id", "7"}, {"/fake/open", "-a", "WezTerm"}}, LevelPane, "wezterm-cli"},
			{"kitty", "linux", nil, session("kitty", map[string]string{"KITTY_WINDOW_ID": "3"}),
				[][]string{{"/fake/kitty", "@", "focus-window", "--match", "id:3"}}, LevelPane, "kitty-remote"},
			{"tmux", "darwin", nil, session("tmux", map[string]string{"TMUX_PANE": "%5"}, "/usr/bin/tmux", "/Applications/iTerm.app/Contents/MacOS/iTerm2"),
				[][]string{{"/fake/tmux", "select-window", "-t", "%5"}, {"/fake/tmux", "select-pane", "-t", "%5"}, {"/fake/open", "-a", "iTerm"}}, LevelPane, "tmux"},
			{"Konsole", "linux", nil, session("Konsole", map[string]string{"KONSOLE_DBUS_SERVICE": ":1.42", "KONSOLE_DBUS_SESSION": "/Sessions/2"}),
				[][]string{{"native:konsole", ":1.42", "/Sessions/2"}}, LevelPane, "konsole-dbus"},
			{"X11 window id", "linux", x11, session("GNOME Terminal", map[string]string{"WINDOWID": "0x04000007"}),
				[][]string{{"/fake/xdotool", "windowactivate", "0x04000007"}}, LevelWindow, "xdotool"},
			{"X11 by pid", "linux", x11, session("GNOME Terminal", nil),
				[][]string{{"/fake/wmctrl", "-lp"}, {"/fake/wmctrl", "-i", "-a", "0x04000007"}}, LevelWindow, "wmctrl-pid"},
			{"sway", "linux", map[string]string{"SWAYSOCK": "/run/sway"}, session("foot", nil),
				[][]string{{"/fake/swaymsg", "[pid=4242]", "focus"}}, LevelWindow, "swaymsg"},
			{"Hyprland", "linux", map[string]string{"HYPRLAND_INSTANCE_SIGNATURE": "x"}, session("foot", nil),
				[][]string{{"/fake/hyprctl", "dispatch", "focuswindow", "pid:4242"}}, LevelWindow, "hyprctl"},
			{"macOS app", "darwin", nil, session("Ghostty", nil),
				[][]string{{"/fake/open", "-a", "Ghostty"}}, LevelApp, "open-app"},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				f := &fakeMachine{env: c.env}
				r := f.system(c.goos).GoTo(t.Context(), c.s)
				if r.Level != c.level || r.Method != c.method {
					t.Fatalf("got %s by %q, want %s by %q", r.Level, r.Method, c.level, c.method)
				}
				if !slices.EqualFunc(f.calls, c.calls, slices.Equal) {
					t.Fatalf("calls %q, want %q", f.calls, c.calls)
				}
			})
		}

		t.Run("on Windows: the tab, the window, then the console window or the app", func(t *testing.T) {
			noWT := map[string]bool{"native:terminalTab": true, "native:terminalWindow": true}
			f := &fakeMachine{fail: noWT}
			if r := f.system("windows").GoTo(t.Context(), session("", nil)); r.Method != "console-window" || r.Level != LevelPane {
				t.Fatalf("got %+v", r)
			}
			want := [][]string{{"native:terminalTab", "4242,4241"}, {"native:terminalWindow", "4242,4241"}, {"native:consoleWindow", "4242,4241"}}
			if !slices.EqualFunc(f.calls, want, slices.Equal) {
				t.Fatalf("calls %q, want %q", f.calls, want)
			}
			f = &fakeMachine{fail: noWT}
			if r := f.system("windows").GoTo(t.Context(), session("Windows Terminal", nil)); r.Method != "windows-terminal" || r.Level != LevelApp {
				t.Fatalf("got %+v", r)
			}
			f = &fakeMachine{fail: map[string]bool{"native:terminalTab": true}}
			if r := f.system("windows").GoTo(t.Context(), session("Windows Terminal", nil)); r.Method != "windows-terminal-window" || r.Level != LevelWindow {
				t.Fatalf("got %+v", r)
			}
		})

		t.Run("the next method when one fails, none when all do", func(t *testing.T) {
			s := session("GNOME Terminal", map[string]string{"WINDOWID": "0x04000007"})
			f := &fakeMachine{env: x11, fail: map[string]bool{"xdotool": true}}
			if r := f.system("linux").GoTo(t.Context(), s); r.Level != LevelWindow || r.Method != "wmctrl" {
				t.Fatalf("got %+v", r)
			}
			f = &fakeMachine{env: x11, fail: map[string]bool{"xdotool": true, "wmctrl": true}}
			r := f.system("linux").GoTo(t.Context(), s)
			if r.Level != LevelNone || r.Method != "" || r.Reason == "" {
				t.Fatalf("got %+v", r)
			}
		})

		t.Run("programs that hang", func(t *testing.T) {
			s := session("GNOME Terminal", map[string]string{"WINDOWID": "0x04000007"})
			f := &fakeMachine{env: x11, hang: true}
			start := time.Now()
			r := f.system("linux").GoTo(t.Context(), s)
			all := time.Since(start)
			if r.Level != LevelNone {
				t.Fatalf("got %+v", r)
			}
			if all > allWait+500*time.Millisecond {
				t.Fatalf("GoTo took %v", all)
			}
			for _, d := range f.took {
				if d > callWait+500*time.Millisecond {
					t.Fatalf("a call took %v", d)
				}
			}
		})
	})

	t.Run("SPEC-Tray-001-AC-51 Go to reaches the window of the app or IDE a Session is in", func(t *testing.T) {
		in := func(app, terminal string, chain ...string) alert.Session {
			s := alert.Session{Terminal: terminal, App: app, Folder: "/home/ada/shop"}
			for i, exe := range chain {
				s.Focus.Chain = append(s.Focus.Chain, platform.Proc{PID: 4242 + i, Exe: exe})
			}
			s.Focus.Agent = s.Focus.Chain[0]
			return s
		}
		// No console of the chain: an Agent in an app has none.
		noConsole := map[string]bool{"native:terminalTab": true, "native:terminalWindow": true, "native:consoleWindow": true}
		for _, c := range []struct {
			name   string
			goos   string
			fail   map[string]bool
			s      alert.Session
			last   []string // the call that reached it
			level  Level
			method string
			hint   string
		}{
			{"Cursor on Windows", "windows", noConsole, in("Cursor", "", "cursor-agent.exe", "Cursor.exe"),
				[]string{"native:editorWindow", "cursor", "/home/ada/shop"}, LevelWindow, "editor-window", "opens the Cursor window, not the agent's own tab"},
			{"Antigravity on Windows", "windows", noConsole, in("Antigravity", "", "node.exe", "Antigravity.exe"),
				[]string{"native:editorWindow", "antigravity", "/home/ada/shop"}, LevelWindow, "editor-window", "opens the Antigravity window, not the agent's own tab"},
			{"the Claude desktop app on Windows", "windows", noConsole, in("Claude", "", "claude.exe", "Claude.exe", "explorer.exe"),
				[]string{"native:appWindow", "claude", "4242,4243,4244"}, LevelApp, "app-window", "brings the app forward; find the tab yourself"},
			{"the Claude desktop app on macOS", "darwin", nil, in("Claude", "", "claude", "Claude Helper", "Claude"),
				[]string{"/fake/open", "-a", "Claude"}, LevelApp, "open-app", "brings the app forward; find the tab yourself"},
			{"a terminal inside Antigravity on Linux", "linux", nil, in("", "VS Code", "node", "bash", "/usr/share/antigravity/antigravity"),
				[]string{"/fake/antigravity", "/home/ada/shop"}, LevelWindow, "editor-cli", "opens the VS Code window, not the terminal tab"},
			{"Kiro on macOS", "darwin", nil, in("Kiro", "", "kiro-cli", "Kiro Helper (Plugin)", "Kiro"),
				[]string{"/fake/kiro", "/home/ada/shop"}, LevelWindow, "editor-cli", "opens the Kiro window, not the agent's own tab"},
		} {
			t.Run(c.name, func(t *testing.T) {
				f := &fakeMachine{fail: c.fail}
				r := f.system(c.goos).GoTo(t.Context(), c.s)
				if r.Level != c.level || r.Method != c.method || r.Hint != c.hint {
					t.Fatalf("got %s by %q with %q, want %s by %q with %q", r.Level, r.Method, r.Hint, c.level, c.method, c.hint)
				}
				if len(f.calls) == 0 || !slices.Equal(f.calls[len(f.calls)-1], c.last) {
					t.Fatalf("calls %q, want the last to be %q", f.calls, c.last)
				}
			})
		}
	})

	t.Run("SPEC-Tray-001-AC-16 Terminal.app and iTerm2 get the fixed script and the tty, then open -a", func(t *testing.T) {
		for _, c := range []struct{ terminal, tty, script, method, app string }{
			{"Terminal", "/dev/ttys003", terminalScript, "osascript-terminal", "Terminal"},
			{"iTerm", "/dev/ttys004", iTermScript, "osascript-iterm", "iTerm"},
		} {
			s := session(c.terminal, nil)
			s.Focus.TTY = c.tty
			f := &fakeMachine{}
			r := f.system("darwin").GoTo(t.Context(), s)
			want := [][]string{{"/fake/osascript", "-e", c.script, c.tty}}
			if r.Level != LevelPane || r.Method != c.method || !slices.EqualFunc(f.calls, want, slices.Equal) {
				t.Fatalf("%s: got %+v, calls %q", c.terminal, r, f.calls)
			}

			// Automation refused: osascript exits 1, and the app comes forward.
			f = &fakeMachine{fail: map[string]bool{"osascript": true}}
			r = f.system("darwin").GoTo(t.Context(), s)
			want = append(want, []string{"/fake/open", "-a", c.app})
			if r.Level != LevelApp || r.Method != "open-app" || !slices.EqualFunc(f.calls, want, slices.Equal) {
				t.Fatalf("%s refused: got %+v, calls %q", c.terminal, r, f.calls)
			}
		}
	})
}

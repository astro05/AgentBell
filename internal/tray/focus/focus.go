// SPDX-License-Identifier: MIT

// Package focus brings an Agent's pane, window or app to the front: the Go to methods of each OS
// and terminal (SPEC-Tray-001 §3.1 "Go to methods"). Every program it starts runs with a deadline
// and gets its values as argv elements (INV-04).
package focus

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/platform"
	"github.com/astro05/AgentBell/internal/tray/vscode"
)

// Level is how far Go to got.
type Level string

// The levels of Go to.
const (
	LevelPane   Level = "pane"   // the exact pane or tab
	LevelWindow Level = "window" // the right window of the terminal or editor
	LevelApp    Level = "app"    // the terminal or editor app, its last used window
	LevelNone   Level = "none"   // nothing came to the front
)

// Result is what Go to reached.
type Result struct {
	Level  Level
	Method string // the method that succeeded, e.g. "wezterm-cli"; "" for none
	Hint   string // one line for the user when Level is below pane
	Reason string // why nothing came to the front (Level none); "" otherwise
}

// The deadlines of INV-04.
const (
	callWait = 2 * time.Second
	allWait  = 5 * time.Second
)

// System is what Go to uses of the machine; tests give their own.
type System struct {
	GOOS     string
	Getenv   func(string) string                                      // the Tray's own environment (X11, sway, Hyprland)
	LookPath func(string) (string, error)                             // finds a program
	Run      func(ctx context.Context, argv []string) (string, error) // runs a program to its end and returns its stdout; non-zero exit is an error
	Native   native                                                   // the OS's own calls (Windows windows, Konsole's D-Bus)
	// VSCode asks AgentBell's helper extension in every VS Code window to show the Agent: the
	// terminal whose shell is in its chain, or Claude Code's panel of its session (D22, D23);
	// it says which window did. nil when the helper isn't installed.
	VSCode func(ctx context.Context, r vscode.Request) (vscode.Answer, error)
	// ClaudeSession is Claude Code's session id of its process pid; "" when unknown. nil: none.
	ClaudeSession func(pid int) string
}

// vscodeWait is how long the VS Code windows are given to answer: they take some 20 ms.
const vscodeWait = time.Second

// native is what a method can't do by running a program.
type native interface {
	// consoleWindow brings the classic console window of one of pids to the front: restored
	// when minimised, then made the foreground window.
	consoleWindow(pids []int) error
	// appWindow brings the top-level window of exe (by executable name), owned by one of pids,
	// else its most recent one, to the front.
	appWindow(exe string, pids []int) error
	// terminalTab selects the tab that shows the console of one of pids in the Windows Terminal
	// window that hosts it, and brings that window to the front (D21).
	terminalTab(pids []int) error
	// terminalWindow brings the Windows Terminal window that hosts the console of one of pids to
	// the front (D21).
	terminalWindow(pids []int) error
	// editorWindow brings to the front the window of exe whose title names the project folder,
	// else one of the folders above it, else the only window of exe (D21).
	editorWindow(exe, folder string) error
	// konsole makes the Konsole session the current one in its window.
	konsole(service, session string) error
}

// errNotHere is a method that doesn't apply on this machine.
var errNotHere = errors.New("not available here")

// errWindowOnly is a method's word that it brought the Agent's window forward, but not the Agent
// in it: Go to reached the window.
var errWindowOnly = errors.New("the window, not the Agent in it")

// Default is the System of this machine.
func Default(getenv func(string) string) System {
	return System{
		GOOS:     runtime.GOOS,
		Getenv:   getenv,
		LookPath: exec.LookPath,
		Run: func(ctx context.Context, argv []string) (string, error) {
			var out strings.Builder
			code, err := platform.RunBounded(ctx, argv, platform.RunOptions{Stdout: &limited{w: &out, n: 1 << 20}})
			if err == nil && code != 0 {
				err = errors.New(filepath.Base(argv[0]) + " exited with " + strconv.Itoa(code))
			}
			return out.String(), err
		},
		Native: nativeCalls{},
		VSCode: vscodeHelper(getenv),
		ClaudeSession: func(pid int) string {
			home, _ := os.UserHomeDir()
			return vscode.ClaudeSession(getenv, home, pid)
		},
	}
}

// vscodeHelper asks the helper extension through AgentBell's state folder; nil when it isn't
// installed.
func vscodeHelper(getenv func(string) string) func(context.Context, vscode.Request) (vscode.Answer, error) {
	home, _ := os.UserHomeDir()
	state := platform.ResolveDirs(runtime.GOOS, getenv, home).State
	if state == "" || !vscode.Installed(vscode.ExtensionsDir(getenv, home)) {
		return nil
	}
	return func(ctx context.Context, r vscode.Request) (vscode.Answer, error) {
		return vscode.Ask(ctx, vscode.Dir(state), r, vscodeWait)
	}
}

// GoTo brings the Session's pane, window or app to the front (D7): its methods in order, the
// first that succeeds giving the level. It never takes longer than 5 s.
func GoTo(ctx context.Context, getenv func(string) string, s alert.Session) Result {
	return Default(getenv).GoTo(ctx, s)
}

// method is one row of Go to methods for one Session.
type method struct {
	name  string
	level Level
	try   func(ctx context.Context) error
}

// GoTo runs s's methods (D7).
func (sys System) GoTo(ctx context.Context, s alert.Session) Result {
	ctx, cancel := context.WithTimeout(ctx, allWait)
	defer cancel()
	reason := "no method fits this terminal"
	for _, m := range sys.methods(s) {
		if ctx.Err() != nil {
			reason = "it took too long"
			break
		}
		err := m.try(ctx)
		if err == nil {
			return Result{Level: m.level, Method: m.name, Hint: hintOf(m.level, s)}
		}
		if errors.Is(err, errWindowOnly) {
			return Result{Level: LevelWindow, Method: m.name, Hint: hintOf(LevelWindow, s)}
		}
		if !errors.Is(err, errNotHere) {
			reason = err.Error()
		}
	}
	return Result{Level: LevelNone, Hint: "can't bring forward", Reason: reason}
}

// TerminalName is the Session's terminal; for a Session without one, the editor the Agent runs
// in when the chain has one (an editor's own Agent panel, D21), else "".
func TerminalName(s alert.Session) string {
	if s.Terminal != "" {
		return s.Terminal
	}
	if _, ok := inChain(s, editors...); ok {
		return "VS Code"
	}
	if _, ok := inChain(s, jetBrains...); ok {
		return "JetBrains"
	}
	return ""
}

// hintOf is the line for the user when Go to reached less than the pane.
func hintOf(l Level, s alert.Session) string {
	terminal := TerminalName(s)
	switch l {
	case LevelWindow:
		if s.Terminal == "" && s.App != "" {
			return "opens the " + s.App + " window, not the agent's own tab" // an Agent in the app itself (D27)
		}
		if terminal == "VS Code" || terminal == "JetBrains" {
			return "opens the " + terminal + " window, not the terminal tab"
		}
		return "brings the window forward, not the tab"
	case LevelApp:
		return "brings the app forward; find the tab yourself"
	}
	return ""
}

// run runs argv with the deadline of one call.
func (sys System) run(ctx context.Context, argv ...string) error {
	_, err := sys.output(ctx, argv...)
	return err
}

// output runs argv with the deadline of one call, and returns what it printed.
func (sys System) output(ctx context.Context, argv ...string) (string, error) {
	path, err := sys.LookPath(argv[0])
	if err != nil {
		return "", errNotHere
	}
	ctx, cancel := context.WithTimeout(ctx, callWait)
	defer cancel()
	return sys.Run(ctx, append([]string{path}, argv[1:]...))
}

// limited writes the first n bytes to w and drops the rest.
type limited struct {
	w io.Writer
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(l.n, len(p))
		l.n -= k
		_, _ = l.w.Write(p[:k])
	}
	return len(p), nil
}

// pids are the process ids of the Session's chain, the Agent first.
func pids(s alert.Session) []int {
	var out []int
	if s.Focus.Agent.PID > 0 {
		out = append(out, s.Focus.Agent.PID)
	}
	for _, p := range s.Focus.Chain {
		if !slices.Contains(out, p.PID) {
			out = append(out, p.PID)
		}
	}
	return out
}

// exeName is a process's executable name, lower-case, without a folder or ".exe".
func exeName(exe string) string {
	base := exe
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	return strings.TrimSuffix(strings.ToLower(base), ".exe")
}

// inChain finds the first process of the chain whose executable name is one of names.
func inChain(s alert.Session, names ...string) (platform.Proc, bool) {
	for _, p := range s.Focus.Chain {
		if slices.Contains(names, exeName(p.Exe)) {
			return p, true
		}
	}
	return platform.Proc{}, false
}

// editors are VS Code and its forks, by the executable name of their command.
var editors = []string{"code", "cursor", "windsurf", "code-insiders", "antigravity", "kiro"}

// appProgram is the program of the Session's app in its chain (SPEC-Alert-001 "Apps"), for an
// app that is no editor and no JetBrains IDE: "" when the Session has no such app.
func appProgram(s alert.Session) string {
	if s.App == "" || s.Terminal != "" || TerminalName(s) != "" {
		return ""
	}
	for _, p := range s.Focus.Chain {
		if name, _ := alert.App([]platform.Proc{p}, platform.Proc{}); name == s.App {
			return exeName(p.Exe)
		}
	}
	return ""
}

// editorParent says whether the Agent's parent is an editor: the process after the Agent in the
// chain.
func editorParent(s alert.Session) bool {
	for i, p := range s.Focus.Chain {
		if p.PID == s.Focus.Agent.PID && i+1 < len(s.Focus.Chain) {
			return slices.Contains(editors, exeName(s.Focus.Chain[i+1].Exe))
		}
	}
	return false
}

// jetBrains are the launchers of the JetBrains IDEs.
var jetBrains = []string{"idea", "idea64", "pycharm", "pycharm64", "goland", "goland64", "webstorm", "webstorm64",
	"clion", "clion64", "rider", "rider64", "phpstorm", "phpstorm64", "rubymine", "rubymine64", "datagrip", "datagrip64", "studio", "studio64"}

// macApps are the apps of the Terminal apps table, as `open -a` names them.
var macApps = map[string]string{
	"Terminal": "Terminal", "iTerm": "iTerm", "WezTerm": "WezTerm", "Ghostty": "Ghostty", "Warp": "Warp",
	"kitty": "kitty", "Alacritty": "Alacritty", "VS Code": "Visual Studio Code", "tmux": "",
}

// The AppleScripts of Terminal.app and iTerm2: fixed, the tty comes as argv (INV-04).
const (
	terminalScript = `on run argv
	set wanted to item 1 of argv
	tell application "Terminal"
		repeat with w in windows
			repeat with t in tabs of w
				if tty of t is wanted then
					set selected of t to true
					set index of w to 1
					activate
					return
				end if
			end repeat
		end repeat
	end tell
	error "no tab has that tty"
end run`
	iTermScript = `on run argv
	set wanted to item 1 of argv
	tell application "iTerm"
		repeat with w in windows
			repeat with t in tabs of w
				repeat with s in sessions of t
					if tty of s is wanted then
						select w
						select t
						select s
						activate
						return
					end if
				end repeat
			end repeat
		end repeat
	end tell
	error "no session has that tty"
end run`
)

// methods lists the Go to methods for s, in order: those of its terminal, then those of any.
func (sys System) methods(s alert.Session) []method {
	var ms []method
	add := func(name string, level Level, try func(ctx context.Context) error) {
		ms = append(ms, method{name, level, try})
	}
	id := func(name string) string { return s.Focus.IDs[name] }
	chain := pids(s)

	// The front of the terminal app, after a method that picked its pane.
	appFront := func(ctx context.Context, app, exe string) {
		switch sys.GOOS {
		case "darwin":
			_ = sys.run(ctx, "open", "-a", app)
		case "windows":
			_ = sys.Native.appWindow(exe, chain)
		}
	}

	// Windows Terminal's tab, then its window, found from the console of the chain: also for a
	// console that Windows handed over to Windows Terminal, which sets no WT_SESSION (D21).
	terminalRows := func() {
		add("windows-terminal-tab", LevelPane, func(context.Context) error { return sys.Native.terminalTab(chain) })
		add("windows-terminal-window", LevelWindow, func(context.Context) error { return sys.Native.terminalWindow(chain) })
	}
	editor := func() {
		name := "code"
		if p, ok := inChain(s, editors...); ok {
			name = exeName(p.Exe)
		}
		if sys.GOOS == "windows" {
			// Not `code <folder>`, which opens a new window when the folder isn't one of its own.
			add("editor-window", LevelWindow, func(context.Context) error {
				if s.Folder == "" {
					return errNotHere
				}
				return sys.Native.editorWindow(name, s.Folder)
			})
			add("editor-app", LevelApp, func(context.Context) error { return sys.Native.appWindow(name, chain) })
			return
		}
		add("editor-cli", LevelWindow, func(ctx context.Context) error {
			if s.Folder == "" {
				return errNotHere
			}
			name := "code"
			if p, ok := inChain(s, editors...); ok {
				name = exeName(p.Exe)
			}
			return sys.run(ctx, name, s.Folder)
		})
	}
	// vscodeAsk: the helper extension shows the Agent (what), then its window is brought forward
	// by the folder the window names (D22).
	vscodeAsk := func(method string, r vscode.Request) {
		if sys.VSCode == nil {
			return
		}
		add(method, LevelPane, func(ctx context.Context) error {
			name := "code"
			if p, ok := inChain(s, editors...); ok {
				name = exeName(p.Exe)
			}
			// On Windows the window of the Agent's folder comes forward at once, while the helper
			// picks the tab: the window shows about 15 ms sooner. The answer corrects it when it
			// names another folder.
			early := errNotHere
			if sys.GOOS == "windows" && s.Folder != "" {
				early = sys.Native.editorWindow(name, s.Folder)
			}
			a, err := sys.VSCode(ctx, r)
			if errors.Is(err, vscode.ErrNoAnswer) {
				return errNotHere
			}
			if err != nil {
				return err
			}
			folder := a.Folder
			if folder == "" {
				folder = s.Folder
			}
			if sys.GOOS == "windows" {
				if early == nil && sameFolder(folder, s.Folder) {
					err = nil // already in front
				} else if err = sys.Native.editorWindow(name, folder); err != nil {
					err = sys.Native.appWindow(name, chain)
				}
			} else if folder == "" {
				err = errNotHere
			} else {
				err = sys.run(ctx, name, folder) // the window that has the folder open comes forward
			}
			if err == nil && a.Shown == "" {
				return errWindowOnly // the window, but not the Agent in it
			}
			return err
		})
	}
	vscodeTerminal := func() { vscodeAsk("vscode-terminal", vscode.Request{PIDs: chain}) }
	// vscodeClaude: Claude Code's own panel, its session known by its process (D23).
	vscodeClaude := func() {
		if s.Agent != "claude-code" || sys.ClaudeSession == nil || s.Focus.Agent.PID <= 0 {
			return
		}
		if id := sys.ClaudeSession(s.Focus.Agent.PID); id != "" {
			vscodeAsk("vscode-claude", vscode.Request{PIDs: chain, ClaudeSession: id})
		}
	}
	jetBrainsIDE := func() {
		add("jetbrains-launcher", LevelWindow, func(ctx context.Context) error {
			p, ok := inChain(s, jetBrains...)
			if !ok || s.Folder == "" {
				return errNotHere
			}
			launcher := exeName(p.Exe)
			if strings.ContainsAny(p.Exe, `/\`) {
				launcher = p.Exe // the IDE's own launcher, by its path
			}
			return sys.run(ctx, launcher, s.Folder)
		})
	}

	switch s.Terminal {
	case "":
		// Claude Code that VS Code started itself (its parent is the editor) is in VS Code's
		// panel, never in a console: its panel is tried first (D23).
		panel := TerminalName(s) == "VS Code" && editorParent(s)
		if panel {
			vscodeClaude()
		}
		if sys.GOOS == "windows" {
			terminalRows()
			add("console-window", LevelPane, func(context.Context) error { return sys.Native.consoleWindow(chain) })
		}
		// An Agent an editor started itself, with no terminal: its Agent panel (D21).
		switch TerminalName(s) {
		case "VS Code":
			if !panel {
				vscodeClaude()
			}
			editor()
		case "JetBrains":
			jetBrainsIDE()
		default:
			// An app that isn't an editor (the Claude desktop app): its window (D27).
			if exe := appProgram(s); exe != "" && sys.GOOS == "windows" {
				add("app-window", LevelApp, func(context.Context) error { return sys.Native.appWindow(exe, chain) })
			}
		}
	case "Windows Terminal":
		if sys.GOOS == "windows" {
			terminalRows()
			add("windows-terminal", LevelApp, func(context.Context) error {
				return sys.Native.appWindow("windowsterminal", chain)
			})
		}
	case "VS Code":
		vscodeTerminal()
		editor()
	case "JetBrains":
		jetBrainsIDE()
	case "WezTerm":
		if pane := id("WEZTERM_PANE"); pane != "" {
			add("wezterm-cli", LevelPane, func(ctx context.Context) error {
				if err := sys.run(ctx, "wezterm", "cli", "activate-pane", "--pane-id", pane); err != nil {
					return err
				}
				appFront(ctx, "WezTerm", "wezterm-gui")
				return nil
			})
		}
	case "kitty":
		if win := id("KITTY_WINDOW_ID"); win != "" {
			add("kitty-remote", LevelPane, func(ctx context.Context) error {
				if err := sys.run(ctx, "kitty", "@", "focus-window", "--match", "id:"+win); err != nil {
					return err
				}
				appFront(ctx, "kitty", "kitty")
				return nil
			})
		}
	case "tmux":
		if pane := id("TMUX_PANE"); pane != "" {
			add("tmux", LevelPane, func(ctx context.Context) error {
				if err := sys.run(ctx, "tmux", "select-window", "-t", pane); err != nil {
					return err
				}
				if err := sys.run(ctx, "tmux", "select-pane", "-t", pane); err != nil {
					return err
				}
				// The terminal tmux runs in: the chain above the tmux client.
				if sys.GOOS == "darwin" {
					for _, p := range s.Focus.Chain {
						if app := terminalOf(p.Exe); app != "" {
							_ = sys.run(ctx, "open", "-a", app)
							break
						}
					}
				}
				return nil
			})
		}
	case "Terminal", "iTerm":
		if sys.GOOS == "darwin" && s.Focus.TTY != "" {
			script, name := terminalScript, "osascript-terminal"
			if s.Terminal == "iTerm" {
				script, name = iTermScript, "osascript-iterm"
			}
			add(name, LevelPane, func(ctx context.Context) error {
				return sys.run(ctx, "osascript", "-e", script, s.Focus.TTY)
			})
		}
	case "Konsole":
		if sys.GOOS == "linux" {
			if service, session := id("KONSOLE_DBUS_SERVICE"), id("KONSOLE_DBUS_SESSION"); service != "" && session != "" {
				add("konsole-dbus", LevelPane, func(context.Context) error { return sys.Native.konsole(service, session) })
			}
		}
	}

	// The rows for any terminal.
	switch sys.GOOS {
	case "darwin":
		if app := macApps[s.Terminal]; app != "" {
			add("open-app", LevelApp, func(ctx context.Context) error { return sys.run(ctx, "open", "-a", app) })
		} else if appProgram(s) != "" {
			app := s.App // one of the Apps table's names: ReadSessions keeps no other
			add("open-app", LevelApp, func(ctx context.Context) error { return sys.run(ctx, "open", "-a", app) })
		}
	case "linux":
		getenv := sys.Getenv
		if getenv("DISPLAY") != "" && getenv("WAYLAND_DISPLAY") == "" {
			if win := id("WINDOWID"); win != "" {
				add("xdotool", LevelWindow, func(ctx context.Context) error { return sys.run(ctx, "xdotool", "windowactivate", win) })
				add("wmctrl", LevelWindow, func(ctx context.Context) error { return sys.run(ctx, "wmctrl", "-i", "-a", win) })
			}
			add("wmctrl-pid", LevelWindow, func(ctx context.Context) error { return sys.wmctrlByPID(ctx, chain) })
		}
		if getenv("SWAYSOCK") != "" {
			add("swaymsg", LevelWindow, func(ctx context.Context) error {
				return firstOf(chain, func(pid int) error {
					return sys.run(ctx, "swaymsg", "[pid="+strconv.Itoa(pid)+"]", "focus")
				})
			})
		}
		if getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
			add("hyprctl", LevelWindow, func(ctx context.Context) error {
				return firstOf(chain, func(pid int) error {
					return sys.run(ctx, "hyprctl", "dispatch", "focuswindow", "pid:"+strconv.Itoa(pid))
				})
			})
		}
	}
	return ms
}

// firstOf tries each pid, nearest first, until one works.
func firstOf(chain []int, try func(pid int) error) error {
	err := errNotHere
	for _, pid := range chain {
		if err = try(pid); err == nil {
			return nil
		}
	}
	return err
}

// wmctrlByPID finds the window whose _NET_WM_PID is in the chain (wmctrl -lp) and raises it.
func (sys System) wmctrlByPID(ctx context.Context, chain []int) error {
	out, err := sys.output(ctx, "wmctrl", "-lp")
	if err != nil {
		return err
	}
	for _, pid := range chain {
		for _, line := range strings.Split(out, "\n") {
			f := strings.Fields(line)
			if len(f) >= 3 && f[2] == strconv.Itoa(pid) {
				return sys.run(ctx, "wmctrl", "-i", "-a", f[0])
			}
		}
	}
	return errors.New("no window of the agent's processes")
}

// terminalOf is the macOS app of a terminal's executable, for tmux's client; "" when not one.
func terminalOf(exe string) string {
	switch exeName(exe) {
	case "terminal":
		return "Terminal"
	case "iterm2":
		return "iTerm"
	case "wezterm-gui", "wezterm":
		return "WezTerm"
	case "kitty":
		return "kitty"
	case "alacritty":
		return "Alacritty"
	case "ghostty":
		return "Ghostty"
	}
	return ""
}

// sameFolder says whether two Windows paths name the same folder, ignoring case and a trailing
// separator.
func sameFolder(a, b string) bool {
	return strings.EqualFold(strings.TrimRight(a, `/\`), strings.TrimRight(b, `/\`))
}

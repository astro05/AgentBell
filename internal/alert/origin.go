// SPDX-License-Identifier: MIT

package alert

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/astro05/AgentBell/internal/alert/desktop"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
)

// terminalApp is one row of the Terminal apps table: the app whose variable holds value, or
// holds anything when value is "".
type terminalApp struct{ variable, value, name string }

// terminalApps is SPEC-Alert-001 §3.1 "Terminal apps", in its order (D14). tmux comes first
// because it runs inside another terminal and passes that one's variables on; Windows Terminal
// comes last because whatever is started from it inherits WT_SESSION.
var terminalApps = []terminalApp{
	{"TERM_PROGRAM", "tmux", "tmux"},
	{"TMUX", "", "tmux"},
	{"TERM_PROGRAM", "vscode", "VS Code"},
	{"TERMINAL_EMULATOR", "JetBrains-JediTerm", "JetBrains"},
	{"TERM_PROGRAM", "iTerm.app", "iTerm"},
	{"TERM_PROGRAM", "Apple_Terminal", "Terminal"},
	{"TERM_PROGRAM", "WezTerm", "WezTerm"},
	{"TERM_PROGRAM", "ghostty", "Ghostty"},
	{"TERM_PROGRAM", "WarpTerminal", "Warp"},
	{"KITTY_WINDOW_ID", "", "kitty"},
	{"ALACRITTY_WINDOW_ID", "", "Alacritty"},
	{"KONSOLE_VERSION", "", "Konsole"},
	{"WT_SESSION", "", "Windows Terminal"},
}

// TerminalApp returns the terminal app the environment shows (SPEC-Alert-001 §3.1 "Terminal
// apps"): the first row that matches; "" when none does. Nothing is guessed.
func TerminalApp(getenv func(string) string) string {
	for _, app := range terminalApps {
		got := getenv(app.variable)
		if got != "" && (app.value == "" || got == app.value) {
			return app.name
		}
	}
	return ""
}

// IsTerminalApp reports whether name is one of the Terminal apps table's names: what _alert
// accepts as --terminal, so that no free text reaches a title through it.
func IsTerminalApp(name string) bool {
	for _, app := range terminalApps {
		if app.name == name {
			return true
		}
	}
	return false
}

// apps is SPEC-Alert-001 §3.1 "Apps" (D28): the desktop apps and IDEs an Agent runs in, by the
// program of their processes.
var apps = map[string]string{
	"code":            "VS Code",
	"code - insiders": "VS Code Insiders",
	"code-insiders":   "VS Code Insiders",
	"cursor":          "Cursor",
	"windsurf":        "Windsurf",
	"antigravity":     "Antigravity",
	"kiro":            "Kiro",
	"claude":          "Claude",
}

// jetBrains is the name of every JetBrains IDE in the Apps table; its launchers are the rows.
const jetBrains = "JetBrains"

func init() {
	for _, launcher := range []string{"idea", "pycharm", "goland", "webstorm", "clion", "rider", "phpstorm", "rubymine", "datagrip", "studio"} {
		apps[launcher], apps[launcher+"64"] = jetBrains, jetBrains
	}
}

// program is a process's program as the Apps table names it: the executable's name in lower
// case, without ".exe" and without what follows " helper" (macOS: "Cursor Helper (Plugin)").
func program(exe string) string {
	name := strings.TrimSuffix(strings.ToLower(exe), ".exe")
	if at := strings.Index(name, " helper"); at > 0 {
		name = name[:at]
	}
	return name
}

// App returns the app of the Apps table an Agent runs in (D28): the nearest program above the
// agent process in chain (notify's ancestors, parent first) that the table names, and whether
// that program is the Agent's parent. The whole chain is read when agent isn't in it. "" when
// there is none: nothing is guessed. An app with the Agent's own program (the Claude desktop app
// above Claude Code) is never called its parent, so it never takes a terminal's place: a launcher
// that starts the Agent under its own name would look the same.
func App(chain []platform.Proc, agent platform.Proc) (name string, parent bool) {
	above := chain
	found := false
	for i, p := range chain {
		if agent.PID != 0 && p.PID == agent.PID {
			above, found = chain[i+1:], true
			break
		}
	}
	for i, p := range above {
		if app := apps[program(p.Exe)]; app != "" {
			return app, found && i == 0 && program(p.Exe) != program(agent.Exe)
		}
	}
	return "", false
}

// IsApp reports whether name is one of the Apps table's names: _alert takes those where it
// takes a terminal, so that no free text reaches a title through it.
func IsApp(name string) bool {
	if name == "" {
		return false
	}
	for _, app := range apps {
		if app == name {
			return true
		}
	}
	return false
}

// origin is the Origin of an Alert as _alert gets it: the project, the terminal or the app (never
// both), and the place that keeps two projects apart in the replacement key.
type origin struct{ project, terminal, app, place, folder string }

// in is o for an Agent whose Focus target is f (Origin step 5): the app takes the terminal's
// place when there is no terminal, or when the app is the Agent's parent, which no terminal is
// between.
func (o origin) in(f FocusTarget) origin {
	app, parent := App(f.Chain, f.Agent)
	if app != "" && (parent || o.terminal == "") {
		o.terminal, o.app = "", app
	}
	return o
}

// where is what the Origin shows after the project: the terminal, else the app.
func (o origin) where() string {
	if o.terminal != "" {
		return o.terminal
	}
	return o.app
}

// originOf works out the Origin of an Alert whose Agent works in folder (§3.1 "Origin"): that
// folder when it is absolute, else the one this process runs in; the terminal from env.
func (a *Alerter) originOf(env cli.Env, folder string) origin {
	if !filepath.IsAbs(folder) {
		folder = ""
		if wd, err := a.getwd(); err == nil {
			folder = wd
		}
	}
	o := origin{terminal: TerminalApp(env.Getenv)}
	if folder != "" {
		o.folder = filepath.Clean(folder)
		o.project, o.place = desktop.Project(folder), desktop.Place(folder)
	}
	return o
}

// shown is the part of the Origin a notification's title shows.
func (o origin) shown() desktop.Origin {
	return desktop.Origin{Project: o.project, Terminal: o.where()}
}

// getwd is the folder this process runs in (Deps.Getwd).
func (a *Alerter) getwd() (string, error) {
	if a.deps.Getwd != nil {
		return a.deps.Getwd()
	}
	return os.Getwd()
}

// args is the Origin as flags of _alert; nothing for what it lacks.
func (o origin) args() []string {
	var args []string
	if o.project != "" {
		args = append(args, "--project", o.project)
	}
	if where := o.where(); where != "" {
		args = append(args, "--terminal", where) // an app goes where a terminal does
	}
	if o.place != "" {
		args = append(args, "--place", o.place)
	}
	return args
}

// valid reports whether an Origin that came through _alert's command line is one notify could
// have sent: a terminal or an app of the tables and a place of 8 lower-case hex characters, or
// none.
func (o origin) valid() bool {
	if o.terminal != "" && !IsTerminalApp(o.terminal) && !IsApp(o.terminal) {
		return false
	}
	if o.place == "" {
		return true
	}
	if len(o.place) != 8 {
		return false
	}
	for _, c := range o.place {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// key is the replacement key of an Alert for agent with this Origin (§3.1 "Replacement key"):
// <agent>-<place>, the Agent ID without a place, and none without an Agent.
func (o origin) key(agent string) string {
	if agent == "" || o.place == "" {
		return agent
	}
	return agent + "-" + o.place
}

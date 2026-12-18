// SPDX-License-Identifier: MIT

package alert

import (
	"os"
	"path/filepath"

	"github.com/astro05/AgentBell/internal/alert/desktop"
	"github.com/astro05/AgentBell/internal/cli"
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

// origin is the Origin of an Alert as _alert gets it: the project, the terminal, and the place
// that keeps two projects apart in the replacement key.
type origin struct{ project, terminal, place, folder string }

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
	return desktop.Origin{Project: o.project, Terminal: o.terminal}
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
	if o.terminal != "" {
		args = append(args, "--terminal", o.terminal)
	}
	if o.place != "" {
		args = append(args, "--place", o.place)
	}
	return args
}

// valid reports whether an Origin that came through _alert's command line is one notify could
// have sent: a terminal of the table and a place of 8 lower-case hex characters, or none.
func (o origin) valid() bool {
	if o.terminal != "" && !IsTerminalApp(o.terminal) {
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

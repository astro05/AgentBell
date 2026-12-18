// SPDX-License-Identifier: MIT

package tray

import (
	"os"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/tray/host"
	"github.com/astro05/AgentBell/internal/tray/vscode"
)

// vscodeExtensions is VS Code's extensions folder.
func (s *state) vscodeExtensions() string {
	home, _ := os.UserHomeDir()
	return vscode.ExtensionsDir(s.env.Getenv, home)
}

// vscodeItem is Settings › VS Code terminal tabs (D22), checked while AgentBell's helper
// extension is installed; there is none when VS Code's command line isn't found and the
// helper isn't installed.
func (s *state) vscodeItem() (host.Item, bool) {
	installed := vscode.Installed(s.vscodeExtensions())
	if !installed {
		if _, err := s.t.deps.LookPath(vscode.Program); err != nil {
			return host.Item{}, false
		}
	}
	return host.Item{ID: s.id("vscode", s.toggleVSCode), Label: labelVSCode, Checkable: true, Checked: installed}, true
}

// toggleVSCode installs the helper extension, or removes it, with VS Code's command line, and
// says how it went in the menu header.
func (s *state) toggleVSCode() {
	installed := vscode.Installed(s.vscodeExtensions())
	run := vscode.Run(s.t.deps.Run)
	var err error
	if installed {
		s.setNote("Removing the VS Code helper…")
		s.redraw()
		err = vscode.Uninstall(s.ctx, run)
	} else {
		s.setNote("Installing the VS Code helper…")
		s.redraw()
		err = vscode.Install(s.ctx, run, s.env.Dirs.Cache, s.env.Dirs.State)
	}
	switch {
	case err != nil:
		s.setError("VS Code: " + err.Error())
	case installed:
		s.setNote("Go to no longer picks VS Code terminal tabs")
	default:
		s.setNote("Go to now picks VS Code terminal tabs")
	}
	s.redraw()
}

// vscodeHints drops the "(VS Code window)" of the rows of Agents in a VS Code terminal while the
// helper is installed: Go to then reaches their tab (D22).
func (s *state) vscodeHints(v *View, list []alert.Session) {
	inTerminal := map[string]bool{}
	for _, x := range list {
		if x.Terminal == "VS Code" {
			inTerminal[x.Key] = true
		}
	}
	if len(inTerminal) == 0 || !vscode.Installed(s.vscodeExtensions()) {
		return
	}
	for _, rows := range [][]Row{v.Running, v.Waiting, v.Done} {
		for i := range rows {
			if inTerminal[rows[i].Key] {
				rows[i].Hint = ""
			}
		}
	}
}

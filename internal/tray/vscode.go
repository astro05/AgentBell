// SPDX-License-Identifier: MIT

package tray

import (
	"os"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/tray/focus"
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

// claudePanelSince is the helper's first version that shows Claude Code's panel (D23).
const claudePanelSince = "1.1.0"

// vscodeHints drops the "(VS Code window)" of the rows Go to takes to the Agent itself while the
// helper is installed: an Agent in a VS Code terminal (D22), and, from helper 1.1.0, Claude
// Code in its own VS Code panel (D23).
func (s *state) vscodeHints(v *View, list []alert.Session) {
	kind := map[string]string{}
	for _, x := range list {
		switch {
		case x.Terminal == "VS Code":
			kind[x.Key] = "terminal"
		case x.Terminal == "" && x.Agent == "claude-code" && focus.TerminalName(x) == "VS Code":
			kind[x.Key] = "claude"
		}
	}
	if len(kind) == 0 {
		return
	}
	version := vscode.InstalledVersion(s.vscodeExtensions())
	if version == "" {
		return
	}
	for _, rows := range [][]Row{v.Running, v.Waiting, v.Done} {
		for i := range rows {
			switch kind[rows[i].Key] {
			case "terminal":
				rows[i].Hint = ""
			case "claude":
				if !vscode.Older(version, claudePanelSince) {
					rows[i].Hint = ""
				}
			}
		}
	}
}

// updateVSCode installs this AgentBell's helper over an older one, once at the Tray's start.
// VS Code windows that are open keep the older one until they reload.
func (s *state) updateVSCode() {
	installed := vscode.InstalledVersion(s.vscodeExtensions())
	if installed == "" || !vscode.Older(installed, vscode.Version) {
		return
	}
	if err := vscode.Install(s.ctx, vscode.Run(s.t.deps.Run), s.env.Dirs.Cache, s.env.Dirs.State); err != nil {
		s.setError("VS Code helper update: " + err.Error())
		return
	}
	s.setNote("VS Code helper updated: reload VS Code windows to use it")
	s.redraw()
}

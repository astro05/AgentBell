// SPDX-License-Identifier: MIT

package tray

import (
	"context"
	"os/exec"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/doctor"
)

// DoctorSection is the Tray section of `agentbell doctor` (§3.2).
func (t *Tray) DoctorSection(env cli.Env) doctor.Section {
	return doctor.Func("Tray", func(context.Context) []doctor.Item {
		var items []doctor.Item
		add := func(label, value string, status doctor.ItemStatus, hint string) {
			items = append(items, doctor.Item{Label: label, Value: value, Status: status, Hint: hint})
		}
		if i, ok := readInstance(env.Dirs); ok && i.live() {
			add("Tray", "running", doctor.StatusInfo, "")
		} else {
			add("Tray", "not running", doctor.StatusInfo, "agentbell tray")
		}
		if autostartFor(t.deps.GOOS, env).exists() {
			add("Start with login", "on", doctor.StatusInfo, "")
		} else {
			add("Start with login", "off", doctor.StatusInfo, "agentbell tray --autostart on")
		}
		switch t.deps.GOOS {
		case "linux":
			if watcherPresent() {
				add("StatusNotifierWatcher", "found", doctor.StatusOK, "")
			} else {
				add("StatusNotifierWatcher", "missing: the tray can't show its icon", doctor.StatusWarn,
					"On GNOME, install and turn on the extension \"AppIndicator and KStatusNotifierItem Support\"")
			}
			for _, helper := range []string{"xdotool", "wmctrl", "swaymsg", "hyprctl"} {
				if _, err := exec.LookPath(helper); err == nil {
					add("Go to helper "+helper, "found", doctor.StatusInfo, "")
				} else {
					add("Go to helper "+helper, "not found", doctor.StatusInfo, "")
				}
			}
		case "darwin":
			add("Automation", "macOS asks once whether AgentBell may control Terminal or iTerm2, for Go to", doctor.StatusInfo,
				"allow it in System Settings › Privacy & Security › Automation")
		}
		return items
	})
}

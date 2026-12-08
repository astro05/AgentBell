// SPDX-License-Identifier: MIT

package platform

import "strings"

// Dirs are the places AgentBell keeps its own files (SPEC-001 §3.1 "Folders").
type Dirs struct {
	ConfigFile string // AGENTBELL_CONFIG if set, else <config dir>/config.json
	State      string // log, cooldown state
	Cache      string // files written for players (e.g. built-in sounds)
}

// ResolveDirs returns the folders for goos, from the environment and the user's home folder.
// It joins paths with goos's own separator, so every OS's layout can be worked out on any OS.
func ResolveDirs(goos string, getenv func(string) string, home string) Dirs {
	var d Dirs
	if goos == "windows" {
		roaming := or(getenv("APPDATA"), home+`\AppData\Roaming`)
		local := or(getenv("LOCALAPPDATA"), home+`\AppData\Local`)
		d = Dirs{
			ConfigFile: roaming + `\agentbell\config.json`,
			State:      local + `\agentbell`,
			Cache:      local + `\agentbell\cache`,
		}
	} else {
		d = Dirs{
			ConfigFile: xdg(getenv("XDG_CONFIG_HOME"), home+"/.config") + "/agentbell/config.json",
			State:      xdg(getenv("XDG_STATE_HOME"), home+"/.local/state") + "/agentbell",
			Cache:      xdg(getenv("XDG_CACHE_HOME"), home+"/.cache") + "/agentbell",
		}
	}
	if file := getenv("AGENTBELL_CONFIG"); file != "" {
		d.ConfigFile = file
	}
	return d
}

// xdg is an XDG base folder: value when it is an absolute path (the XDG specification tells
// programs to ignore a relative one), otherwise fallback.
func xdg(value, fallback string) string {
	if strings.HasPrefix(value, "/") {
		return value
	}
	return fallback
}

func or(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

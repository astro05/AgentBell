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
//
// A field is "" when its folder is unknown: home is "" and the folder's own variable is not set
// (EC-21). Treat an empty field as a folder that can't be written, never as a path.
func ResolveDirs(goos string, getenv func(string) string, home string) Dirs {
	var d Dirs
	if goos == "windows" {
		roaming := or(getenv("APPDATA"), under(home, `\AppData\Roaming`))
		local := or(getenv("LOCALAPPDATA"), under(home, `\AppData\Local`))
		d = Dirs{
			ConfigFile: under(roaming, `\agentbell\config.json`),
			State:      under(local, `\agentbell`),
			Cache:      under(local, `\agentbell\cache`),
		}
	} else {
		d = Dirs{
			ConfigFile: under(xdg(getenv("XDG_CONFIG_HOME"), under(home, "/.config")), "/agentbell/config.json"),
			State:      under(xdg(getenv("XDG_STATE_HOME"), under(home, "/.local/state")), "/agentbell"),
			Cache:      under(xdg(getenv("XDG_CACHE_HOME"), under(home, "/.cache")), "/agentbell"),
		}
	}
	if file := getenv("AGENTBELL_CONFIG"); file != "" {
		d.ConfigFile = file
	}
	return d
}

// under is the path rest below base, or "" when base is unknown.
func under(base, rest string) string {
	if base == "" {
		return ""
	}
	return base + rest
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

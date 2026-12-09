// SPDX-License-Identifier: MIT

package sound

import (
	"io/fs"

	"github.com/astro05/AgentBell/internal/platform"
)

// wslgPulse is the PulseAudio server of WSLg.
const wslgPulse = "/mnt/wslg/PulseServer"

// Select returns the players that can work on this machine right now, in the order to try them
// (SPEC-Alert-001 §3.1 "Usable players"). Everything it reads from the system comes in as an
// argument, so each OS's rules can be checked on any OS.
//
// A player is usable only when its program is found and its sound server or device exists. Both
// checks are cheap; starting a player with nothing to talk to is not, and some hang.
func Select(goos string, wsl bool, getenv func(string) string,
	lookPath func(string) (string, error), stat func(string) (fs.FileInfo, error),
	glob func(string) ([]string, error)) []Player {
	exists := func(path string) bool {
		_, err := stat(path)
		return err == nil
	}
	runtimeDir := getenv("XDG_RUNTIME_DIR")
	inRuntimeDir := func(name string) bool { return runtimeDir != "" && exists(runtimeDir+"/"+name) }

	var players []Player
	add := func(name string, usable bool, args ...string) {
		if !usable {
			return
		}
		if path, err := lookPath(name); err == nil {
			players = append(players, program{name: name, argv: append([]string{path}, args...)})
		}
	}
	switch goos {
	case "windows":
		players = append(players, systemPlayer())
	case "darwin":
		add("afplay", true)
	case "linux":
		if wsl {
			// WSLg's PulseAudio server, else the Windows host's PowerShell (D8).
			add("paplay", getenv("PULSE_SERVER") != "" || exists(wslgPulse))
			if path := platform.HostPowerShell(lookPath, stat); path != "" {
				players = append(players, newHostPlayer(path))
			}
			break
		}
		add("pw-play", getenv("PIPEWIRE_REMOTE") != "" || inRuntimeDir("pipewire-0"))
		add("paplay", getenv("PULSE_SERVER") != "" || inRuntimeDir("pulse/native"))
		devices, _ := glob("/dev/snd/pcmC*D*p") // playback devices; no match and a bad pattern are both "none"
		add("aplay", len(devices) > 0, "-q")
	}
	return players
}

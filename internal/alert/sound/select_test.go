// SPDX-License-Identifier: MIT

package sound_test

import (
	"io/fs"
	"os"
	"path"
	"slices"
	"testing"

	"github.com/astro05/AgentBell/internal/alert/sound"
)

// machine is what Select may read from a system: programs on PATH, variables, files and devices.
type machine struct {
	programs []string
	vars     map[string]string
	files    []string // the paths that exist
}

func (m machine) names(goos string) []string {
	lookPath := func(name string) (string, error) {
		if slices.Contains(m.programs, name) {
			return "/usr/bin/" + name, nil
		}
		return "", fs.ErrNotExist
	}
	stat := func(path string) (fs.FileInfo, error) {
		if slices.Contains(m.files, path) {
			return os.Stat(".") // any FileInfo: Select only asks whether the path exists
		}
		return nil, fs.ErrNotExist
	}
	glob := func(pattern string) ([]string, error) {
		var found []string
		for _, f := range m.files {
			if ok, _ := path.Match(pattern, f); ok {
				found = append(found, f)
			}
		}
		return found, nil
	}
	names := []string{}
	for _, p := range sound.Select(goos, false, func(name string) string { return m.vars[name] }, lookPath, stat, glob) {
		names = append(names, p.Name())
	}
	return names
}

func TestSelect(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-21 only players whose program and sound server exist are usable", func(t *testing.T) {
		runtimeDir := map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"}
		for _, c := range []struct {
			name    string
			goos    string
			machine machine
			want    []string
		}{
			{
				name: "linux, all three players with their servers",
				goos: "linux",
				machine: machine{
					programs: []string{"pw-play", "paplay", "aplay"},
					vars:     runtimeDir,
					files:    []string{"/run/user/1000/pipewire-0", "/run/user/1000/pulse/native", "/dev/snd/pcmC0D0p"},
				},
				want: []string{"pw-play", "paplay", "aplay"},
			},
			{
				name:    "linux, only paplay, with PULSE_SERVER",
				goos:    "linux",
				machine: machine{programs: []string{"paplay"}, vars: map[string]string{"PULSE_SERVER": "unix:/tmp/pulse"}},
				want:    []string{"paplay"},
			},
			{
				name:    "linux, pw-play without pipewire-0",
				goos:    "linux",
				machine: machine{programs: []string{"pw-play"}, vars: runtimeDir},
				want:    []string{},
			},
			{
				name:    "linux, aplay with a playback device",
				goos:    "linux",
				machine: machine{programs: []string{"aplay"}, files: []string{"/dev/snd/pcmC0D0p"}},
				want:    []string{"aplay"},
			},
			{
				name:    "linux, aplay with only a control device",
				goos:    "linux",
				machine: machine{programs: []string{"aplay"}, files: []string{"/dev/snd/controlC0"}},
				want:    []string{},
			},
			{name: "linux, nothing", goos: "linux", want: []string{}},
			{name: "darwin with afplay", goos: "darwin", machine: machine{programs: []string{"afplay"}}, want: []string{"afplay"}},
			{name: "windows", goos: "windows", want: []string{"PlaySound"}},
		} {
			if got := c.machine.names(c.goos); !slices.Equal(got, c.want) {
				t.Errorf("%s: got %v; want %v", c.name, got, c.want)
			}
		}
	})
}

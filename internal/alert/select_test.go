// SPDX-License-Identifier: MIT

package alert_test

import (
	"io/fs"
	"slices"
	"testing"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/alert/desktop"
	"github.com/astro05/AgentBell/internal/alert/sound"
)

// wslHost is what sound.Select and desktop.Select may read in a WSL distribution.
type wslHost struct {
	programs []string          // found on PATH
	vars     map[string]string // environment variables
}

func (h wslHost) lookPath(name string) (string, error) {
	if slices.Contains(h.programs, name) {
		return "/usr/bin/" + name, nil
	}
	return "", fs.ErrNotExist
}

func (wslHost) stat(string) (fs.FileInfo, error) { return nil, fs.ErrNotExist }

func (wslHost) glob(string) ([]string, error) { return nil, nil }

func (h wslHost) getenv(name string) string { return h.vars[name] }

func TestWSL(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-35 WSL plays through WSLg or the Windows host, else rings the bell", func(t *testing.T) {
		for _, c := range []struct {
			name               string
			host               wslHost
			players, notifiers []string
		}{
			{
				name:      "WSLg",
				host:      wslHost{programs: []string{"paplay", "powershell.exe"}, vars: map[string]string{"PULSE_SERVER": "unix:/mnt/wslg/PulseServer"}},
				players:   []string{"paplay", "powershell.exe"},
				notifiers: []string{"powershell.exe"},
			},
			{
				name:      "no WSLg",
				host:      wslHost{programs: []string{"paplay", "powershell.exe"}},
				players:   []string{"powershell.exe"},
				notifiers: []string{"powershell.exe"},
			},
			{name: "no WSLg, no Windows interop", host: wslHost{programs: []string{"paplay"}}, players: []string{}, notifiers: []string{}},
		} {
			players := sound.Select("linux", true, c.host.getenv, c.host.lookPath, c.host.stat, c.host.glob)
			notifiers := desktop.Select("linux", true, t.TempDir(), c.host.getenv, c.host.lookPath, c.host.stat)
			names := func(n int, name func(int) string) []string {
				got := []string{}
				for i := range n {
					got = append(got, name(i))
				}
				return got
			}
			if got := names(len(players), func(i int) string { return players[i].Name() }); !slices.Equal(got, c.players) {
				t.Errorf("%s: players %v; want %v", c.name, got, c.players)
			}
			if got := names(len(notifiers), func(i int) string { return notifiers[i].Name() }); !slices.Equal(got, c.notifiers) {
				t.Errorf("%s: notifiers %v; want %v", c.name, got, c.notifiers)
			}
			if len(players) > 0 {
				continue
			}
			// Neither: Dispatch rings the terminal bell, as with no player anywhere.
			outcome, got := machine{noPlayer: true, notifiers: notifiers, bell: true}.dispatch(t, alert.Request{Agent: "codex", Event: alert.EventDone, Session: "s1"})
			if outcome != alert.OutcomeBell || got.bells != 1 || len(got.started) != 0 {
				t.Errorf("%s: Dispatch returned %q, rang %d times, started %d processes; want bell, one ring, none", c.name, outcome, got.bells, len(got.started))
			}
		}
	})
}

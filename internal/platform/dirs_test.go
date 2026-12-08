// SPDX-License-Identifier: MIT

package platform_test

import (
	"testing"

	"github.com/astro05/AgentBell/internal/platform"
)

func TestResolveDirs(t *testing.T) {
	t.Run("SPEC-001-AC-14 the folders of each OS follow its variables, then the home folder", func(t *testing.T) {
		for _, c := range []struct {
			name string
			goos string
			vars map[string]string
			home string
			want platform.Dirs
		}{
			{
				name: "windows",
				goos: "windows",
				vars: map[string]string{"APPDATA": `C:\Users\José Núñez\AppData\Roaming`, "LOCALAPPDATA": `C:\Users\José Núñez\AppData\Local`},
				home: `C:\Users\José Núñez`,
				want: platform.Dirs{
					ConfigFile: `C:\Users\José Núñez\AppData\Roaming\agentbell\config.json`,
					State:      `C:\Users\José Núñez\AppData\Local\agentbell`,
					Cache:      `C:\Users\José Núñez\AppData\Local\agentbell\cache`,
				},
			},
			{
				// Not in the table: where Windows itself puts both folders when the variables are unset.
				name: "windows without the variables",
				goos: "windows",
				home: `C:\Users\me`,
				want: platform.Dirs{
					ConfigFile: `C:\Users\me\AppData\Roaming\agentbell\config.json`,
					State:      `C:\Users\me\AppData\Local\agentbell`,
					Cache:      `C:\Users\me\AppData\Local\agentbell\cache`,
				},
			},
			{
				name: "linux with XDG variables",
				goos: "linux",
				vars: map[string]string{"XDG_CONFIG_HOME": "/x/config", "XDG_STATE_HOME": "/x/state", "XDG_CACHE_HOME": "/x/cache"},
				home: "/home/me",
				want: platform.Dirs{ConfigFile: "/x/config/agentbell/config.json", State: "/x/state/agentbell", Cache: "/x/cache/agentbell"},
			},
			{
				name: "linux without them",
				goos: "linux",
				home: "/home/me",
				want: platform.Dirs{ConfigFile: "/home/me/.config/agentbell/config.json", State: "/home/me/.local/state/agentbell", Cache: "/home/me/.cache/agentbell"},
			},
			{
				name: "darwin with XDG variables",
				goos: "darwin",
				vars: map[string]string{"XDG_CONFIG_HOME": "/x/config", "XDG_STATE_HOME": "/x/state", "XDG_CACHE_HOME": "/x/cache"},
				home: "/Users/me",
				want: platform.Dirs{ConfigFile: "/x/config/agentbell/config.json", State: "/x/state/agentbell", Cache: "/x/cache/agentbell"},
			},
			{
				name: "darwin with relative XDG values, which are ignored",
				goos: "darwin",
				vars: map[string]string{"XDG_CONFIG_HOME": "config", "XDG_STATE_HOME": "./state", "XDG_CACHE_HOME": "../cache"},
				home: "/Users/me",
				want: platform.Dirs{ConfigFile: "/Users/me/.config/agentbell/config.json", State: "/Users/me/.local/state/agentbell", Cache: "/Users/me/.cache/agentbell"},
			},
			{
				name: "AGENTBELL_CONFIG on linux",
				goos: "linux",
				vars: map[string]string{"AGENTBELL_CONFIG": "/x/y.json", "XDG_CONFIG_HOME": "/x/config"},
				home: "/home/me",
				want: platform.Dirs{ConfigFile: "/x/y.json", State: "/home/me/.local/state/agentbell", Cache: "/home/me/.cache/agentbell"},
			},
			{
				name: "AGENTBELL_CONFIG on windows",
				goos: "windows",
				vars: map[string]string{"AGENTBELL_CONFIG": "/x/y.json", "APPDATA": `C:\R`, "LOCALAPPDATA": `C:\L`},
				home: `C:\Users\me`,
				want: platform.Dirs{ConfigFile: "/x/y.json", State: `C:\L\agentbell`, Cache: `C:\L\agentbell\cache`},
			},
			// No home folder (EC-21): a folder exists only if its own variable gives it.
			{
				name: "linux without a home folder",
				goos: "linux",
				want: platform.Dirs{},
			},
			{
				name: "darwin without a home folder, with a cache variable",
				goos: "darwin",
				vars: map[string]string{"XDG_CACHE_HOME": "/x/cache", "XDG_STATE_HOME": "state"},
				want: platform.Dirs{Cache: "/x/cache/agentbell"},
			},
			{
				name: "linux without a home folder, with AGENTBELL_CONFIG",
				goos: "linux",
				vars: map[string]string{"AGENTBELL_CONFIG": "/x/y.json"},
				want: platform.Dirs{ConfigFile: "/x/y.json"},
			},
			{
				name: "windows without a home folder",
				goos: "windows",
				want: platform.Dirs{},
			},
			{
				name: "windows without a home folder, with APPDATA",
				goos: "windows",
				vars: map[string]string{"APPDATA": `C:\R`},
				want: platform.Dirs{ConfigFile: `C:\R\agentbell\config.json`},
			},
		} {
			got := platform.ResolveDirs(c.goos, func(name string) string { return c.vars[name] }, c.home)

			if got != c.want {
				t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
			}
		}
	})
}

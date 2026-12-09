// SPDX-License-Identifier: MIT

package update_test

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/astro05/AgentBell/internal/update"
)

// noNetwork returns a client that fails every request and counts them.
func noNetwork(requests *atomic.Int32) update.Get {
	return func(context.Context, string, string, bool) (*update.Response, error) {
		requests.Add(1)
		return nil, errors.New("no network in this test")
	}
}

func TestDetectMethod(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-33 package-manager copies are told apart and refused without a request", func(t *testing.T) {
		for _, c := range []struct {
			exe, goos, home string
			vars            map[string]string
			want            update.Method
			command         string
		}{
			{"/opt/homebrew/Cellar/agentbell/1.2.3/bin/agentbell", "darwin", "/Users/u", nil, update.Homebrew, "brew upgrade agentbell"},
			{"/home/linuxbrew/.linuxbrew/Cellar/agentbell/1.2.3/bin/agentbell", "linux", "/home/u", nil, update.Homebrew, "brew upgrade agentbell"},
			{`C:\Users\u\scoop\apps\agentbell\current\agentbell.exe`, "windows", `C:\Users\u`, nil, update.Scoop, "scoop update agentbell"},
			{`C:\Users\u\AppData\Local\Microsoft\WinGet\Packages\astro05.AgentBell_Microsoft.Winget.Source_8wekyb3d8bbwe\agentbell.exe`, "windows", `C:\Users\u`, nil, update.WinGet, "winget upgrade astro05.AgentBell"},
			{"/home/u/go/bin/agentbell", "linux", "/home/u", nil, update.Go, "go install github.com/astro05/AgentBell/cmd/agentbell@latest"},
			{`C:\Users\u\go\bin\agentbell.exe`, "windows", `C:\Users\u`, nil, update.Go, "go install github.com/astro05/AgentBell/cmd/agentbell@latest"},
			{"/opt/gobin/agentbell", "linux", "/home/u", map[string]string{"GOBIN": "/opt/gobin"}, update.Go, "go install github.com/astro05/AgentBell/cmd/agentbell@latest"},
			{"/srv/go/bin/agentbell", "linux", "/home/u", map[string]string{"GOPATH": "/tmp/x:/srv/go"}, update.Go, "go install github.com/astro05/AgentBell/cmd/agentbell@latest"},
			{"/home/u/.local/bin/agentbell", "linux", "/home/u", nil, update.Standalone, ""},
			{`C:\Users\u\AppData\Local\Programs\agentbell\agentbell.exe`, "windows", `C:\Users\u`, nil, update.Standalone, ""},
		} {
			got := update.DetectMethod(c.exe, c.goos, func(name string) string { return c.vars[name] }, c.home)
			if got != c.want || got.Command() != c.command {
				t.Errorf("DetectMethod(%s, %s) = %q, command %q; want %q, %q", c.exe, c.goos, got, got.Command(), c.want, c.command)
			}
		}

		// The update command refuses the four managed copies of this OS's kind, with no request.
		requests := &atomic.Int32{}
		get := noNetwork(requests)
		home := t.TempDir()
		managed := []struct{ path, command string }{
			{home + "/Cellar/agentbell/1.2.3/bin/agentbell", "brew upgrade agentbell"},
			{home + "/go/bin/agentbell", "go install github.com/astro05/AgentBell/cmd/agentbell@latest"},
		}
		if runtime.GOOS == "windows" {
			managed = []struct{ path, command string }{
				{home + `\scoop\apps\agentbell\current\agentbell.exe`, "scoop update agentbell"},
				{home + `\Microsoft\WinGet\Packages\astro05.AgentBell_x\agentbell.exe`, "winget upgrade astro05.AgentBell"},
				{home + `\go\bin\agentbell.exe`, "go install github.com/astro05/AgentBell/cmd/agentbell@latest"},
			}
		}
		for _, exe := range managed {
			got := run(t, nil, install{}, runOpts{get: get, exe: exe.path, home: home}, "--yes")
			want := "agentbell: installed with "
			if !got.failedWith("E_MANAGED_INSTALL") || !strings.Contains(got.stderr, want) || !strings.Contains(got.stderr, "update it with: "+exe.command+" (E_MANAGED_INSTALL)") {
				t.Errorf("update of %s: exit %d, stderr %q; want E_MANAGED_INSTALL naming %q", exe.path, got.exit, got.stderr, exe.command)
			}
		}
		if n := requests.Load(); n != 0 {
			t.Errorf("update made %d requests for managed copies; want none", n)
		}
	})
}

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
	t.Run("SPEC-Distribution-001-AC-33 only go install copies are refused, without a request; everything else is standalone", func(t *testing.T) {
		const goCommand = "go install github.com/astro05/AgentBell/cmd/agentbell@latest"
		for _, c := range []struct {
			exe, goos, home string
			vars            map[string]string
			want            update.Method
			command         string
		}{
			{"/home/u/go/bin/agentbell", "linux", "/home/u", nil, update.Go, goCommand},
			{`C:\Users\u\go\bin\agentbell.exe`, "windows", `C:\Users\u`, nil, update.Go, goCommand},
			{"/opt/gobin/agentbell", "linux", "/home/u", map[string]string{"GOBIN": "/opt/gobin"}, update.Go, goCommand},
			{"/srv/go/bin/agentbell", "linux", "/home/u", map[string]string{"GOPATH": "/tmp/x:/srv/go"}, update.Go, goCommand},
			{"/home/u/.local/bin/agentbell", "linux", "/home/u", nil, update.Standalone, ""},
			{`C:\Users\u\AppData\Local\Programs\agentbell\agentbell.exe`, "windows", `C:\Users\u`, nil, update.Standalone, ""},
			// Folders of the package managers 1.0.0 was published to (REQ-Distribution-001 plan D4).
			{"/opt/homebrew/Cellar/agentbell/1.0.0/bin/agentbell", "darwin", "/Users/u", nil, update.Standalone, ""},
			{`C:\Users\u\scoop\apps\agentbell\current\agentbell.exe`, "windows", `C:\Users\u`, nil, update.Standalone, ""},
			{`C:\Users\u\AppData\Local\Microsoft\WinGet\Packages\astro05.AgentBell_Microsoft.Winget.Source_8wekyb3d8bbwe\agentbell.exe`, "windows", `C:\Users\u`, nil, update.Standalone, ""},
		} {
			got := update.DetectMethod(c.exe, c.goos, func(name string) string { return c.vars[name] }, c.home)
			if got != c.want || got.Command() != c.command {
				t.Errorf("DetectMethod(%s, %s) = %q, command %q; want %q, %q", c.exe, c.goos, got, got.Command(), c.want, c.command)
			}
		}

		// The update command refuses a go install copy, with no request.
		requests := &atomic.Int32{}
		home := t.TempDir()
		exe := home + "/go/bin/agentbell"
		if runtime.GOOS == "windows" {
			exe = home + `\go\bin\agentbell.exe`
		}
		got := run(t, nil, install{}, runOpts{get: noNetwork(requests), exe: exe, home: home}, "--yes")
		if !got.failedWith("E_MANAGED_INSTALL") || !strings.Contains(got.stderr, "agentbell: installed with go; update it with: "+goCommand+" (E_MANAGED_INSTALL)") {
			t.Errorf("update of %s: exit %d, stderr %q; want E_MANAGED_INSTALL naming %q", exe, got.exit, got.stderr, goCommand)
		}
		if n := requests.Load(); n != 0 {
			t.Errorf("update made %d requests for a go install copy; want none", n)
		}
	})
}

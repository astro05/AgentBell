// SPDX-License-Identifier: MIT

package desktop_test

import (
	"os"
	"slices"
	"testing"

	"github.com/astro05/AgentBell/internal/alert/desktop"
)

// selected runs Select for a machine with these variables and programs, and real files.
func selected(t *testing.T, goos string, vars map[string]string, lookPath func(string) (string, error)) []desktop.Notifier {
	t.Helper()
	return desktop.Select(goos, false, t.TempDir(), func(name string) string { return vars[name] }, lookPath, os.Stat)
}

func names(notifiers []desktop.Notifier) []string {
	names := []string{}
	for _, n := range notifiers {
		names = append(names, n.Name())
	}
	return names
}

func TestSelect(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-32 without a session bus, Linux shows a notification with notify-send, or not at all", func(t *testing.T) {
		const title, body = "Codex: finished", "The agent finished its turn."
		f := fakePrograms(t, "notify-send=ok")
		noBus := map[string]string{"XDG_RUNTIME_DIR": t.TempDir()} // the folder is there; a "bus" in it is not

		got := selected(t, "linux", noBus, f.lookPath)

		if !slices.Equal(names(got), []string{"notify-send"}) {
			t.Fatalf("with notify-send on PATH: selected %q; want [notify-send]", names(got))
		}
		if err := got[0].Show(t.Context(), desktop.Notification{AgentID: "codex", Title: title, Body: body}); err != nil {
			t.Fatal(err)
		}
		if want := [][]string{{"--app-name=AgentBell", "--", title, desktop.Markup(body)}}; !slices.EqualFunc(f.runs(t), want, slices.Equal[[]string]) {
			t.Errorf("notify-send ran as %q; want %q", f.runs(t), want)
		}

		if got := selected(t, "linux", noBus, noPrograms); len(got) != 0 {
			t.Errorf("without notify-send: selected %q; want none", names(got))
		}

		// The other machines, for the order of their notifiers.
		runtimeDir := t.TempDir()
		if err := os.WriteFile(runtimeDir+"/bus", nil, 0o600); err != nil {
			t.Fatal(err)
		}
		windows := fakePrograms(t, `System32\WindowsPowerShell\v1.0\powershell.exe=ok`)
		mac := fakePrograms(t, "osascript=ok")
		for _, tc := range []struct {
			name     string
			goos     string
			vars     map[string]string
			lookPath func(string) (string, error)
			want     []string
		}{
			{"Linux with the bus's address", "linux", map[string]string{"DBUS_SESSION_BUS_ADDRESS": "unix:path=/run/user/1000/bus"}, f.lookPath, []string{"D-Bus", "notify-send"}},
			{"Linux with the bus's socket", "linux", map[string]string{"XDG_RUNTIME_DIR": runtimeDir}, noPrograms, []string{"D-Bus"}},
			{"Linux with nothing", "linux", nil, noPrograms, []string{}},
			{"macOS", "darwin", nil, mac.lookPath, []string{"osascript"}},
			{"macOS without osascript", "darwin", nil, noPrograms, []string{}},
			{"Windows", "windows", map[string]string{"SystemRoot": windows.dir}, noPrograms, []string{"toast", "PowerShell"}},
			{"Windows without Windows PowerShell", "windows", map[string]string{"SystemRoot": t.TempDir()}, noPrograms, []string{"toast"}},
			{"an OS AgentBell doesn't know", "plan9", nil, f.lookPath, []string{}},
		} {
			if got := names(selected(t, tc.goos, tc.vars, tc.lookPath)); !slices.Equal(got, tc.want) {
				t.Errorf("%s: selected %q; want %q", tc.name, got, tc.want)
			}
		}
	})
}

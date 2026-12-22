// SPDX-License-Identifier: MIT

package e2e

import (
	"os"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

func TestFirstSetup(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-58 the program's First setup writes Desktop notifications on and turns Phone alerts and the Tray on; no tray is a note", func(t *testing.T) {
		m := newMachine(t, []*setuptest.Fake{fakeJSON()})
		if err := os.Remove(m.config); err != nil {
			t.Fatal(err)
		}
		got := m.run(t, "setup", "--agents", "fake-json", "--yes")
		want := "✓ Desktop notifications are on (to turn them off: agentbell config set desktopNotification.enabled false).\n✓ Phone alerts are on: when an agent needs you, its name, the event and the project's name are sent to ntfy.sh.\n  To get them on your phone: agentbell phone. To turn them off: agentbell phone off.\n✓ The AgentBell tray is running, and starts when you sign in (to stop that: agentbell tray --autostart off).\n"
		if got.code != 0 || got.stderr != "" || !strings.HasSuffix(got.stdout, want) {
			t.Errorf("first setup: exit %d, stderr %q, stdout\n%s\nwant it to end with\n%s", got.code, got.stderr, got.stdout, want)
		}
		if r := m.run(t, "config", "get", "desktopNotification.enabled"); strings.TrimSpace(r.stdout) != "true" {
			t.Errorf("config get desktopNotification.enabled: %q, stderr %q; want true", r.stdout, r.stderr)
		}
		// SPEC-Setup-001-AC-59 through the program: on, with a name, which setup did not show.
		if r := m.run(t, "config", "get", "phone.enabled"); strings.TrimSpace(r.stdout) != "true" {
			t.Errorf("config get phone.enabled: %q, stderr %q; want true", r.stdout, r.stderr)
		}
		if file := readFile(t, m.config); !strings.Contains(file, `"channel": "ab-`) || strings.Contains(got.stdout, "ab-") {
			t.Errorf("first setup: config file %q, stdout %q; want a Channel name in the file and none in the output", file, got.stdout)
		}
		if record := readFile(t, m.record); record != "TurnOnTray\n" {
			t.Errorf("first setup did outside HOME: %q; want the Tray turned on once", record)
		}
		if got = m.run(t, "setup", "--agents", "fake-json", "--yes"); got.code != 0 || strings.Contains(got.stdout, "tray") || readFile(t, m.record) != "TurnOnTray\n" {
			t.Errorf("second setup: exit %d, stdout %q, record %q; want no Tray again", got.code, got.stdout, readFile(t, m.record))
		}

		m = newMachine(t, []*setuptest.Fake{fakeJSON()})
		if err := os.Remove(m.config); err != nil {
			t.Fatal(err)
		}
		m.environ = with(m.environ, map[string]string{"E2EFAKE_TRAY": "none"})
		got = m.run(t, "setup", "--agents", "fake-json", "--yes")
		if note := "ℹ There is no system tray on this desktop, so the AgentBell tray is off.\n"; got.code != 0 || got.stderr != "" || !strings.HasSuffix(got.stdout, note) {
			t.Errorf("no tray: exit %d, stderr %q, stdout\n%s\nwant it to end with %q", got.code, got.stderr, got.stdout, note)
		}
	})
}

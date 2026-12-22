// SPDX-License-Identifier: MIT

package setup_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/config"
	"github.com/astro05/AgentBell/internal/setup"
)

// firstBox is a box whose next setup is the First setup: no config file, and a Tray that counts
// how often it is turned on and answers err.
func firstBox(t *testing.T, err error) (box, *int) {
	t.Helper()
	b := newBox(t, fakeJSON())
	if rmErr := os.Remove(b.config); rmErr != nil {
		t.Fatal(rmErr)
	}
	calls := new(int)
	b.turnOnTray = func(context.Context, cli.Env) error {
		*calls++
		return err
	}
	return b, calls
}

// notifications reads the box's config file: whether it exists, and Desktop notifications.
func (b box) notifications(t *testing.T) (exists, on bool) {
	t.Helper()
	if _, err := os.Stat(b.config); err != nil {
		return false, false
	}
	c, problems := config.Load(b.config)
	if len(problems) > 0 {
		t.Fatalf("config file: %v", problems)
	}
	return true, c.DesktopNotification.Enabled
}

func TestFirstSetup(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-55 the First setup turns on Desktop notifications and the Tray, and later setups don't again", func(t *testing.T) {
		b, calls := firstBox(t, nil)
		got := b.run(t, "setup", "--agents", "fake-json", "--yes")
		want := "✓ Fake JSON  installed\n✓ Desktop notifications are on (to turn them off: agentbell config set desktopNotification.enabled false).\n✓ The AgentBell tray is running, and starts when you sign in (to stop that: agentbell tray --autostart off).\n"
		if got.exit != 0 || !strings.HasSuffix(got.stdout, want) || got.stderr != "" {
			t.Errorf("first setup: exit %d, stdout %q, stderr %q; want 0, ending %q", got.exit, got.stdout, got.stderr, want)
		}
		if exists, on := b.notifications(t); !exists || !on || *calls != 1 {
			t.Errorf("first setup: config file %v, notifications %v, Tray turned on %d times; want true, true, 1", exists, on, *calls)
		}
		got = b.run(t, "setup", "--agents", "fake-json", "--yes")
		if got.exit != 0 || strings.Contains(got.stdout, "Desktop notifications") || strings.Contains(got.stdout, "tray") || *calls != 1 {
			t.Errorf("second setup: exit %d, stdout %q, Tray turned on %d times; want 0, neither line, 1", got.exit, got.stdout, *calls)
		}
	})

	t.Run("SPEC-Setup-001-AC-56 a person at a terminal is asked nothing more: both are on", func(t *testing.T) {
		b, calls := firstBox(t, nil)
		b.answer = "y\n" // Apply these changes?, and nothing else
		got := b.run(t, "setup", "--agents", "fake-json")
		if got.exit != 0 || got.stderr != "? Apply these changes? [y/N] " {
			t.Errorf("a person: exit %d, stderr %q; want 0 and only the question Apply these changes?", got.exit, got.stderr)
		}
		if exists, on := b.notifications(t); !exists || !on || *calls != 1 {
			t.Errorf("a person: config file %v, notifications %v, Tray turned on %d times; want true, true, 1", exists, on, *calls)
		}

		// A person who says no to the changes: nothing written, nothing turned on.
		b, calls = firstBox(t, nil)
		b.answer = "n\n"
		got = b.run(t, "setup", "--agents", "fake-json")
		if exists, _ := b.notifications(t); got.exit != 0 || exists || *calls != 0 {
			t.Errorf("no to the changes: exit %d, config file %v, Tray turned on %d times; want 0, none, 0", got.exit, exists, *calls)
		}
	})

	t.Run("SPEC-Setup-001-AC-57 no tray, a Tray that fails, --dry-run, --json and no Tray to offer", func(t *testing.T) {
		b, _ := firstBox(t, setup.ErrNoTray)
		got := b.run(t, "setup", "--agents", "fake-json", "--yes")
		if want := "ℹ There is no system tray on this desktop, so the AgentBell tray is off.\n"; got.exit != 0 || !strings.HasSuffix(got.stdout, want) {
			t.Errorf("no tray: exit %d, stdout %q; want 0, ending %q", got.exit, got.stdout, want)
		}

		b, _ = firstBox(t, errors.New("access is denied"))
		got = b.run(t, "setup", "--agents", "fake-json", "--yes")
		if want := "agentbell: warning: the AgentBell tray can't be turned on: access is denied\n"; got.exit != 0 || got.stderr != want {
			t.Errorf("failing Tray: exit %d, stderr %q; want 0 and %q", got.exit, got.stderr, want)
		}

		b, calls := firstBox(t, nil)
		got = b.run(t, "setup", "--agents", "fake-json", "--dry-run")
		if exists, _ := b.notifications(t); got.exit != 0 || exists || *calls != 0 || strings.Contains(got.stdout, "Desktop notifications") {
			t.Errorf("--dry-run: exit %d, stdout %q, config file %v, Tray turned on %d times; want 0, nothing written or asked", got.exit, got.stdout, exists, *calls)
		}

		got = b.run(t, "setup", "--agents", "fake-json", "--yes", "--json")
		var doc map[string]any
		if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil {
			t.Errorf("--json: stdout is no JSON document: %v\n%s", err, got.stdout)
		}
		if exists, on := b.notifications(t); got.exit != 0 || !exists || !on || *calls != 1 {
			t.Errorf("--json: exit %d, notifications %v, Tray turned on %d times; want 0, on, 1", got.exit, on, *calls)
		}

		b, _ = firstBox(t, nil)
		b.turnOnTray = nil
		got = b.run(t, "setup", "--agents", "fake-json", "--yes")
		if got.exit != 0 || !strings.HasSuffix(got.stdout, "✓ Desktop notifications are on (to turn them off: agentbell config set desktopNotification.enabled false).\n") {
			t.Errorf("no Tray to offer: exit %d, stdout %q; want 0, ending with the notifications line", got.exit, got.stdout)
		}
	})

	t.Run("SPEC-Setup-001-AC-59 the First setup turns Phone alerts on between the two, says what is sent, and never shows the name", func(t *testing.T) {
		const phoneLines = "✓ Phone alerts are on: when an agent needs you, its name, the event and the project's name are sent to ntfy.sh.\n  To get them on your phone: agentbell phone. To turn them off: agentbell phone off.\n"
		// The stand-in does what phone.TurnOn does to the config file, and counts.
		phone := func(calls *int, err error) func(cli.Env) error {
			return func(env cli.Env) error {
				*calls++
				if err != nil {
					return err
				}
				if err := config.Set(env.Dirs.ConfigFile, "phone.channel", "ab-7f3k-9q2x-w4m8"); err != nil {
					return err
				}
				return config.Set(env.Dirs.ConfigFile, "phone.enabled", "true")
			}
		}
		on := func(b box) bool {
			c, _ := config.Load(b.config)
			return c.Phone.Enabled
		}

		b, _ := firstBox(t, nil)
		calls := new(int)
		b.turnOnPhone = phone(calls, nil)
		got := b.run(t, "setup", "--agents", "fake-json", "--yes")
		want := "✓ Desktop notifications are on (to turn them off: agentbell config set desktopNotification.enabled false).\n" + phoneLines + "✓ The AgentBell tray is running, and starts when you sign in (to stop that: agentbell tray --autostart off).\n"
		if got.exit != 0 || !strings.HasSuffix(got.stdout, want) || got.stderr != "" {
			t.Errorf("first setup: exit %d, stdout %q, stderr %q; want 0, ending %q", got.exit, got.stdout, got.stderr, want)
		}
		if strings.Contains(got.stdout+got.stderr+strings.Join(got.log, "\n"), "9q2x") {
			t.Errorf("first setup shows the Channel name: stdout %q, log %q", got.stdout, got.log)
		}
		if !on(b) || *calls != 1 {
			t.Errorf("first setup: Phone alerts on %v, turned on %d times; want true, 1", on(b), *calls)
		}
		// A user who turned them off keeps them off at the next setup.
		if err := config.Set(b.config, "phone.enabled", "false"); err != nil {
			t.Fatal(err)
		}
		got = b.run(t, "setup", "--agents", "fake-json", "--yes")
		if got.exit != 0 || strings.Contains(got.stdout, "Phone alerts") || on(b) || *calls != 1 {
			t.Errorf("second setup: exit %d, stdout %q, on %v, turned on %d times; want 0, no line, off, 1", got.exit, got.stdout, on(b), *calls)
		}

		// A failure is a warning, and setup goes on to the Tray.
		b, tray := firstBox(t, nil)
		calls = new(int)
		b.turnOnPhone = phone(calls, errors.New("access is denied"))
		got = b.run(t, "setup", "--agents", "fake-json", "--yes")
		if warn := "agentbell: warning: phone alerts can't be turned on: access is denied\n"; got.exit != 0 || got.stderr != warn || strings.Contains(got.stdout, "Phone alerts") || *tray != 1 {
			t.Errorf("failing: exit %d, stderr %q, stdout %q, Tray %d; want 0, %q, no line, 1", got.exit, got.stderr, got.stdout, *tray, warn)
		}

		// --dry-run and a no turn nothing on; --json turns them on and stays one document.
		b, _ = firstBox(t, nil)
		calls = new(int)
		b.turnOnPhone = phone(calls, nil)
		got = b.run(t, "setup", "--agents", "fake-json", "--dry-run")
		if got.exit != 0 || *calls != 0 || strings.Contains(got.stdout, "Phone alerts") {
			t.Errorf("--dry-run: exit %d, stdout %q, turned on %d times; want 0, no line, 0", got.exit, got.stdout, *calls)
		}
		b.answer = "n\n"
		if got = b.run(t, "setup", "--agents", "fake-json"); got.exit != 0 || *calls != 0 {
			t.Errorf("no to the changes: exit %d, turned on %d times; want 0, 0", got.exit, *calls)
		}
		got = b.run(t, "setup", "--agents", "fake-json", "--yes", "--json")
		var doc map[string]any
		if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil {
			t.Errorf("--json: stdout is no JSON document: %v\n%s", err, got.stdout)
		}
		if got.exit != 0 || !on(b) || *calls != 1 {
			t.Errorf("--json: exit %d, on %v, turned on %d times; want 0, on, 1", got.exit, on(b), *calls)
		}
	})
}

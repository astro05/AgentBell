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
		want := "✓ Fake JSON  installed\n✓ Desktop notifications are on.\n✓ The AgentBell tray is running, and starts when you sign in.\n"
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

	t.Run("SPEC-Setup-001-AC-56 a person is asked, Enter is yes, and no to each leaves it off", func(t *testing.T) {
		b, calls := firstBox(t, nil)
		b.answer = "y\n\n\n" // Apply these changes?, then Enter to both
		got := b.run(t, "setup", "--agents", "fake-json")
		for _, q := range []string{
			"? Show a desktop notification too, when an agent finishes or needs you? [Y/n] ",
			"? Show AgentBell in the system tray, and start it when you sign in? [Y/n] ",
		} {
			if !strings.Contains(got.stderr, q) {
				t.Errorf("Enter: stderr %q; want the question %q", got.stderr, q)
			}
		}
		if exists, on := b.notifications(t); got.exit != 0 || !exists || !on || *calls != 1 {
			t.Errorf("Enter: exit %d, notifications %v, Tray turned on %d times; want 0, on, 1", got.exit, on, *calls)
		}

		b, calls = firstBox(t, nil)
		b.answer = "y\nn\nno\n"
		got = b.run(t, "setup", "--agents", "fake-json")
		want := "ℹ Desktop notifications are off; turn them on with: agentbell config set desktopNotification.enabled true\nℹ The AgentBell tray is off; start it with: agentbell tray\n"
		if exists, on := b.notifications(t); got.exit != 0 || !strings.HasSuffix(got.stdout, want) || !exists || on || *calls != 0 {
			t.Errorf("no: exit %d, stdout %q, config file %v, notifications %v, Tray turned on %d times; want 0, ending %q, the file, off, 0", got.exit, got.stdout, exists, on, *calls, want)
		}
		if got = b.run(t, "setup", "--agents", "fake-json", "--yes"); strings.Contains(got.stdout, "Desktop notifications") {
			t.Errorf("after no: the next setup asked again: %q", got.stdout)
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
		if got.exit != 0 || !strings.HasSuffix(got.stdout, "✓ Desktop notifications are on.\n") {
			t.Errorf("no Tray to offer: exit %d, stdout %q; want 0, ending with the notifications line", got.exit, got.stdout)
		}
	})
}

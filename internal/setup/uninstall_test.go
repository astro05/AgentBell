// SPDX-License-Identifier: MIT

package setup_test

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

func TestUninstallTray(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-53 --purge stops the Tray and removes its sign-in entry before any folder goes; without it neither", func(t *testing.T) {
		b := newBox(t, fakeJSON())
		var calls []string
		b.tray = &calls
		if got := b.run(t, "setup", "--agents", "fake-json", "--yes"); got.exit != 0 {
			t.Fatalf("setup: exit %d, stderr %q", got.exit, got.stderr)
		}
		got := b.run(t, "uninstall", "--all", "--purge", "--yes")
		want := []string{"StopTray state=true", "RemoveAutostart state=true", "RemoveAppRegistration state=false"}
		if got.exit != 0 || !slices.Equal(calls, want) {
			t.Errorf("uninstall --purge: exit %d, stderr %q, calls %q; want 0 and %q", got.exit, got.stderr, calls, want)
		}
		calls = nil
		if got := b.run(t, "setup", "--agents", "fake-json", "--yes"); got.exit != 0 {
			t.Fatalf("setup: exit %d, stderr %q", got.exit, got.stderr)
		}
		if got := b.run(t, "uninstall", "--agents", "fake-json", "--yes"); got.exit != 0 || len(calls) != 0 {
			t.Errorf("uninstall without --purge: exit %d, calls %q; want 0 and none", got.exit, calls)
		}
	})

	t.Run("SPEC-Setup-001-AC-54 a Tray that won't stop or an entry that stays is a problem, and the rest of the purge is done", func(t *testing.T) {
		for _, tc := range []struct {
			name                  string
			stopErr, autostartErr error
			want                  []string
		}{
			{"the Tray won't stop", errors.New("the AgentBell tray (pid 42) didn't stop: access denied"), nil, []string{"run 'agentbell tray --stop' (E_TRAY_STOP)"}},
			{"the entry stays", nil, errors.New("the login entry can't be changed: remove /h/.config/autostart/agentbell-tray.desktop: permission denied"), []string{"agentbell-tray.desktop: permission denied (E_AUTOSTART_WRITE)"}},
			{"both", errors.New("the AgentBell tray (pid 42) didn't stop: access denied"), errors.New("the login entry can't be changed: denied"), []string{"(E_TRAY_STOP)", "(E_AUTOSTART_WRITE)"}},
		} {
			b := newBox(t, fakeJSON())
			b.stopErr, b.autostartErr = tc.stopErr, tc.autostartErr
			if got := b.run(t, "setup", "--agents", "fake-json", "--yes"); got.exit != 0 {
				t.Fatalf("setup: exit %d, stderr %q", got.exit, got.stderr)
			}
			b.write(t, "state/agentbell/config.json", []byte("{}\n"))
			got := b.run(t, "uninstall", "--all", "--purge", "--yes")
			if got.exit != 3 || !strings.Contains(got.stdout, "Deleted AgentBell's own settings, log and cache.") {
				t.Errorf("%s: exit %d, stdout %q; want 3, and the rest of the purge done", tc.name, got.exit, got.stdout)
			}
			for _, w := range tc.want {
				if !strings.Contains(got.stderr, w) {
					t.Errorf("%s: stderr %q; want %q", tc.name, got.stderr, w)
				}
			}
			if _, err := os.Stat(b.path("state/agentbell/config.json")); !os.IsNotExist(err) {
				t.Errorf("%s: the config file is still there (%v)", tc.name, err)
			}
		}
	})
}

func TestUninstall(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-24 a file the user changed since setup keeps its backup", func(t *testing.T) {
		fake := fakeJSON()
		b := newBox(t, fake)
		b.write(t, fake.File, []byte(userSettings))
		if got := b.run(t, "setup", "--agents", "fake-json", "--yes"); got.exit != 0 {
			t.Fatalf("setup: exit %d, stderr %q", got.exit, got.stderr)
		}
		// The user adds a setting of their own.
		const model = "  \"model\": \"opus\",\n"
		changed := strings.Replace(string(b.read(t, fake.File)), model, model+"  \"theme\": \"dark\",\n", 1)
		b.write(t, fake.File, []byte(changed))

		got := b.run(t, "uninstall", "--agents", "fake-json", "--yes")
		backup := b.path(fake.File) + edit.BackupSuffix
		wantEnd := "✓ Fake JSON  removed\n" +
			"  backup kept → " + backup + " (the file changed since setup)\n" +
			"To remove the agentbell program itself, see \"Uninstall\" in the README.\n"
		if got.exit != 0 || !strings.HasSuffix(got.stdout, wantEnd) || got.stderr != "" {
			t.Errorf("uninstall: exit %d, stderr %q, stdout\n%s\nwant 0, nothing, and at the end\n%s", got.exit, got.stderr, got.stdout, wantEnd)
		}
		const want = "{\n  \"model\": \"opus\",\n  \"theme\": \"dark\",\n  \"env\": { \"API_KEY\": \"API_KEY_SECRET_123\" }\n}\n"
		if file := string(b.read(t, fake.File)); file != want {
			t.Errorf("after uninstall the file is\n%s\nwant\n%s", file, want)
		}
		if kept := string(b.read(t, fake.File+edit.BackupSuffix)); kept != userSettings {
			t.Errorf("the backup holds %q; want the file as it was before setup", kept)
		}
		if got, want := b.files(t, fake.File), []string{"settings.json", "settings.json.agentbell.bak"}; !slices.Equal(got, want) {
			t.Errorf("the folder holds %q; want %q", got, want)
		}
		if st := b.state(fake); st.State != setup.HookAbsent {
			t.Errorf("after uninstall Check is %q; want absent", st.State)
		}
		// Nothing of what the file holds is printed (INV-09).
		if strings.Contains(got.stdout+got.stderr, "API_KEY_SECRET_123") {
			t.Errorf("uninstall printed what the file holds:\n%s", got.stdout)
		}
		if want := "level=info cmd=uninstall agent=fake-json event= outcome=removed code="; !slices.Contains(got.log, want) {
			t.Errorf("the log has %q; want a record %q", got.log, want)
		}

		// Without a change of the user's the file is as before, and the backup goes.
		b = newBox(t, fake)
		b.write(t, fake.File, []byte(userSettings))
		b.run(t, "setup", "--agents", "fake-json", "--yes")
		clean := b.run(t, "uninstall", "--all", "--yes")
		if clean.exit != 0 || strings.Contains(clean.stdout, "backup kept") || string(b.read(t, fake.File)) != userSettings || len(b.files(t, fake.File)) != 1 {
			t.Errorf("uninstall of an unchanged file: exit %d, stdout\n%s\nfolder %q; want the file as it was, alone, and no backup named", clean.exit, clean.stdout, b.files(t, fake.File))
		}
	})
}

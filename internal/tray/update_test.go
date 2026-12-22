// SPDX-License-Identifier: MIT

package tray_test

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/config"
	"github.com/astro05/AgentBell/internal/tray"
	"github.com/astro05/AgentBell/internal/tray/host"
)

// startTray runs a Tray in the foreground until the returned function is called.
func (m *machine) startTray(t *testing.T) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(m.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.run(ctx, "tray", "--foreground")
	}()
	stop = func() { cancel(); <-done }
	t.Cleanup(stop)
	m.waitFor(t, "the Tray to run", func() bool { return tray.Running(m.dirs) && m.host.current().Menu != nil })
	return stop
}

// updateItem is the label of the menu's "Update to …" item and of the item after it; "" for none.
func (m *machine) updateItem() (label, next string) {
	menu := m.host.current().Menu
	at := slices.IndexFunc(menu, func(it host.Item) bool { return strings.HasPrefix(it.Label, "Update to ") })
	if at < 0 || at+1 >= len(menu) {
		return "", ""
	}
	return menu[at].Label, menu[at+1].Label
}

func TestUpdateNotice(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-54 a newer release shows one notification and a menu item for as long as it is newer", func(t *testing.T) {
		t.Cleanup(tray.SetAskEvery(50 * time.Millisecond))
		m := newMachine(t)
		if err := config.Set(m.configFile, "desktopNotification.enabled", "true"); err != nil {
			t.Fatal(err)
		}
		var tag atomic.Value
		tag.Store("v1.4.0")
		m.latest = func() string { return tag.Load().(string) }
		notice := [][2]string{{"AgentBell v1.4.0 is available", "Open the tray menu and choose Update to v1.4.0."}}

		stop := m.startTray(t)
		m.waitFor(t, "the item of v1.4.0", func() bool { label, _ := m.updateItem(); return label == "Update to v1.4.0…" })
		if _, next := m.updateItem(); next != "Settings" {
			t.Errorf("the item after Update to v1.4.0… is %q; want Settings", next)
		}
		m.waitFor(t, "the notification", func() bool { return len(m.shownNotices()) > 0 })
		time.Sleep(300 * time.Millisecond) // asked several times more: still one notification
		if got := m.shownNotices(); !reflect.DeepEqual(got, notice) {
			t.Fatalf("notifications %q; want %q", got, notice)
		}
		m.host.click(t, "Update to v1.4.0…")
		if n := m.updates.Load(); n != 1 {
			t.Errorf("the click started the update %d times; want once", n)
		}

		stop()
		m.startTray(t)
		m.waitFor(t, "the item of v1.4.0 in the second Tray", func() bool { label, _ := m.updateItem(); return label == "Update to v1.4.0…" })
		time.Sleep(300 * time.Millisecond)
		if got := m.shownNotices(); len(got) != 1 {
			t.Errorf("the second Tray showed a notification again: %q", got[1:])
		}

		if err := config.Set(m.configFile, "desktopNotification.enabled", "false"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(1200 * time.Millisecond) // the Tray reads its config at its next tick
		tag.Store("v1.5.0")
		m.waitFor(t, "the item of v1.5.0", func() bool { label, _ := m.updateItem(); return label == "Update to v1.5.0…" })
		time.Sleep(300 * time.Millisecond)
		if got := m.shownNotices(); len(got) != 1 {
			t.Errorf("with Desktop notifications off a notification was shown: %q", got[1:])
		}

		tag.Store("")
		m.waitFor(t, "the item to go", func() bool { label, _ := m.updateItem(); return label == "" })
	})

	t.Run("SPEC-Tray-001-AC-55 Settings › Check for updates turns the check off and on", func(t *testing.T) {
		t.Cleanup(tray.SetAskEvery(50 * time.Millisecond))
		m := newMachine(t)
		if err := config.Set(m.configFile, "update.check", "false"); err != nil {
			t.Fatal(err)
		}
		var asked atomic.Int32
		m.latest = func() string { asked.Add(1); return "v1.4.0" }

		m.startTray(t)
		time.Sleep(1500 * time.Millisecond) // more than a tick
		check, ok := m.host.item("Settings", "Check for updates")
		if label, _ := m.updateItem(); !ok || !check.Checkable || check.Checked || asked.Load() != 0 || label != "" {
			t.Fatalf("with update.check false: item %+v (found %v), asked %d times, %q in the menu; want it unchecked, nothing asked and no Update to item",
				check, ok, asked.Load(), label)
		}
		settings, _ := m.host.item("Settings")
		at := slices.IndexFunc(settings.Children, func(it host.Item) bool { return it.Label == "Check for updates" })
		if at < 1 || settings.Children[at-1].Label != "Update AgentBell…" {
			t.Errorf("Settings %v; want Check for updates after Update AgentBell…", labels(settings.Children))
		}

		m.host.click(t, "Settings", "Check for updates")
		if c, _ := config.Load(m.configFile); !c.Update.Check {
			t.Error("the first click left update.check false")
		}
		m.waitFor(t, "the item of v1.4.0", func() bool { label, _ := m.updateItem(); return label == "Update to v1.4.0…" && asked.Load() > 0 })

		m.host.click(t, "Settings", "Check for updates")
		if c, _ := config.Load(m.configFile); c.Update.Check {
			t.Error("the second click left update.check true")
		}
		m.waitFor(t, "the item to go", func() bool { label, _ := m.updateItem(); return label == "" })
	})
}

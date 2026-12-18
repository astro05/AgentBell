// SPDX-License-Identifier: MIT

package host

import (
	"bufio"
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// privateBus starts a session bus of the test's own and points DBUS_SESSION_BUS_ADDRESS at it.
func privateBus(t *testing.T) {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("no dbus-daemon on this machine")
	}
	cmd := exec.Command(daemon, "--session", "--nofork", "--print-address=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	address, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(address))
}

// client is one more connection to the private bus.
func client(t *testing.T, owns string) *dbus.Conn {
	t.Helper()
	conn, err := sessionBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if owns != "" {
		if reply, err := conn.RequestName(owns, dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
			t.Fatalf("owning %s: %v %v", owns, reply, err)
		}
	}
	return conn
}

// fakeWatcher is a StatusNotifierWatcher that records the items registered with it.
type fakeWatcher struct {
	mu    sync.Mutex
	items []string
}

func (w *fakeWatcher) RegisterStatusNotifierItem(sender dbus.Sender, service string) *dbus.Error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.items = append(w.items, string(sender)+" "+service)
	return nil
}

// labels are the labels of a GetLayout reply's children, a submenu's as "parent/child".
func layoutLabels(children []dbus.Variant, prefix string) []string {
	var out []string
	for _, c := range children {
		node, ok := c.Value().([]any)
		if !ok || len(node) != 3 {
			continue
		}
		props, _ := node[1].(map[string]dbus.Variant)
		label, _ := props["label"].Value().(string)
		if t, _ := props["type"].Value().(string); t == "separator" {
			label = "-"
		}
		out = append(out, prefix+label)
		sub, _ := node[2].([]dbus.Variant)
		out = append(out, layoutLabels(sub, prefix+label+"/")...)
	}
	return out
}

func TestSNI(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-20 without a watcher the host is unavailable with the hint; with one the item and its menu are on the bus", func(t *testing.T) {
		privateBus(t)
		look := Look{Tooltip: "AgentBell · 1 running · 1 waiting", Menu: []Item{
			{Label: "AgentBell · 1 running · 1 waiting", Disabled: true},
			{Separator: true},
			{ID: 7, Label: "Waiting · claude-code · shop · 3m"},
			{Label: "Projects", Children: []Item{{Label: "shop", Children: []Item{{ID: 9, Label: "Mute for 1 hour"}}}}},
			{ID: 11, Label: "Sound", Checkable: true, Checked: true},
			{ID: 12, Label: "Quit"},
		}}

		err := New().Run(t.Context(), look, Events{}, func() { t.Error("ready without a watcher") })
		var u *Unavailable
		if !errors.As(err, &u) || !errors.Is(err, ErrUnavailable) || !strings.Contains(u.Hint, "AppIndicator") {
			t.Fatalf("got %v", err)
		}

		watcher := &fakeWatcher{}
		wconn := client(t, watcherName)
		if err := wconn.Export(watcher, watcherPath, watcherName); err != nil {
			t.Fatal(err)
		}
		clicked := make(chan int, 1)
		ready := make(chan struct{})
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			done <- New().Run(ctx, look, Events{Clicked: func(id int) { clicked <- id }}, func() { close(ready) })
		}()
		t.Cleanup(func() { cancel(); <-done }) //nolint:errcheck // Run has ended; its error was looked at above
		select {
		case <-ready:
		case err := <-done:
			t.Fatalf("Run: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatal("not ready in 5 s")
		}
		watcher.mu.Lock()
		items := slices.Clone(watcher.items)
		watcher.mu.Unlock()
		if len(items) != 1 || !strings.Contains(items[0], "org.kde.StatusNotifierItem-") {
			t.Fatalf("registered %q", items)
		}
		service := strings.Fields(items[0])[1]

		c := client(t, "")
		var menu dbus.ObjectPath
		if err := c.Object(service, itemPath).Call("org.freedesktop.DBus.Properties.Get", 0, itemIface, "Menu").Store(&menu); err != nil || menu != menuPath {
			t.Fatalf("Menu %q, %v", menu, err)
		}
		var revision uint32
		var root []any
		if err := c.Object(service, menu).Call(menuIface+".GetLayout", 0, int32(0), int32(-1), []string{}).Store(&revision, &root); err != nil {
			t.Fatal(err)
		}
		children, _ := root[2].([]dbus.Variant)
		got := layoutLabels(children, "")
		want := []string{"AgentBell · 1 running · 1 waiting", "-", "Waiting · claude-code · shop · 3m",
			"Projects", "Projects/shop", "Projects/shop/Mute for 1 hour", "Sound", "Quit"}
		if !slices.Equal(got, want) {
			t.Fatalf("menu %q, want %q", got, want)
		}
		if err := c.Object(service, menu).Call(menuIface+".Event", 0, int32(9), "clicked", dbus.MakeVariant(""), uint32(0)).Err; err != nil {
			t.Fatal(err)
		}
		select {
		case id := <-clicked:
			if id != 9 {
				t.Fatalf("clicked %d", id)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no click")
		}
	})
}

// fakeNotifications is the notification service: it records Notify, numbers its notifications,
// and fails while fail is set.
type fakeNotifications struct {
	mu    sync.Mutex
	calls [][]any
	next  uint32
	fail  bool
}

func (n *fakeNotifications) Notify(app string, replaces uint32, icon, title, body string, actions []string,
	hints map[string]dbus.Variant, timeout int32) (uint32, *dbus.Error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.fail {
		return 0, dbus.MakeFailedError(errors.New("the service is broken"))
	}
	n.calls = append(n.calls, []any{replaces, title, body, actions})
	n.next++
	return n.next, nil
}

func TestShowNotification(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-21 the Tray's notifications replace each other and their click is Go to", func(t *testing.T) {
		privateBus(t)
		service := &fakeNotifications{next: 40}
		nconn := client(t, notifyName)
		if err := nconn.Export(service, notifyPath, notifyIface); err != nil {
			t.Fatal(err)
		}
		went := make(chan string, 1)
		if err := serveNotifications(client(t, ""), func(s string) { went <- s }); err != nil {
			t.Fatal(err)
		}

		c := client(t, "")
		show := func() bool {
			t.Helper()
			var ok bool
			if err := c.Object(TrayName, TrayPath).Call(TrayIface+".ShowNotification", 0,
				"T", "B", "claude-code-3fa9c2e1", "0123456789abcdef").Store(&ok); err != nil {
				t.Fatal(err)
			}
			return ok
		}
		first, second := show(), show()
		if !first || !second {
			t.Fatal("ShowNotification returned false")
		}
		service.mu.Lock()
		calls := slices.Clone(service.calls)
		service.mu.Unlock()
		actions := []string{"default", "Go to"}
		if len(calls) != 2 || calls[0][0] != uint32(0) || calls[1][0] != uint32(41) ||
			!slices.Equal(calls[0][3].([]string), actions) || !slices.Equal(calls[1][3].([]string), actions) ||
			calls[1][1] != "T" || calls[1][2] != "B" {
			t.Fatalf("Notify calls %v", calls)
		}

		if err := nconn.Emit(notifyPath, notifyIface+".ActionInvoked", uint32(42), "default"); err != nil {
			t.Fatal(err)
		}
		select {
		case s := <-went:
			if s != "0123456789abcdef" {
				t.Fatalf("Go to %q", s)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("the click didn't Go to")
		}

		service.mu.Lock()
		service.fail = true
		service.mu.Unlock()
		if show() {
			t.Fatal("ShowNotification returned true while the service fails")
		}
	})
}

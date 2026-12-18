// SPDX-License-Identifier: MIT

package desktop_test

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/astro05/AgentBell/internal/alert/desktop"
)

// privateBus starts a session bus of the test's own and returns its address. Nothing of the
// machine's real session is touched.
func privateBus(t *testing.T) string {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("dbus-daemon is not installed on this CI runner")
		}
		t.Skip("needs dbus-daemon")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	cmd := exec.CommandContext(ctx, daemon, "--session", "--nofork", "--print-address", "--address=unix:tmpdir="+t.TempDir())
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		_ = cmd.Wait()
	})
	address, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("dbus-daemon printed no address: %v", err)
	}
	return strings.TrimSpace(address)
}

// call is what one Notify call carried.
type call struct {
	AppName  string
	Replaces uint32
	Icon     string
	Summary  string
	Body     string
	Actions  []string
	Urgency  any
	Timeout  int32
}

// notifications is a fake org.freedesktop.Notifications: it notes each call and hands out ids.
type notifications struct {
	mu    sync.Mutex
	next  uint32
	calls []call
}

func (s *notifications) Notify(appName string, replaces uint32, icon, summary, body string, actions []string, hints map[string]dbus.Variant, timeout int32) (uint32, *dbus.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, call{appName, replaces, icon, summary, body, actions, hints["urgency"].Value(), timeout})
	s.next++
	return s.next, nil
}

func TestBus(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-46 the replacement key is the Agent and the place: one notification per Agent and project", func(t *testing.T) {
		address := privateBus(t)
		conn, err := dbus.Connect(address)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		server := &notifications{next: 6} // the ids will be 7, 8, 9, 10
		if err := conn.Export(server, "/org/freedesktop/Notifications", "org.freedesktop.Notifications"); err != nil {
			t.Fatal(err)
		}
		if reply, err := conn.RequestName("org.freedesktop.Notifications", dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
			t.Fatalf("the fake notification service didn't get its name: %v, %v", reply, err)
		}
		state := filepath.Join(t.TempDir(), "agentbell")
		vars := map[string]string{"DBUS_SESSION_BUS_ADDRESS": address}
		got := desktop.Select("linux", false, state, func(name string) string { return vars[name] }, noPrograms, os.Stat)
		if len(got) != 1 || got[0].Name() != "D-Bus" {
			t.Fatalf("selected %q; want [D-Bus]", names(got))
		}
		for _, n := range []desktop.Notification{
			{Key: "a-11111111", Title: "A \u00b7 alpha: finished", Body: "1"},
			{Key: "a-11111111", Title: "A \u00b7 alpha: needs your input", Body: "2"},
			{Key: "a-22222222", Title: "A \u00b7 beta: finished", Body: "3"},
			{Key: "a", Title: "A: finished", Body: "4"},
		} {
			if err := got[0].Show(t.Context(), n); err != nil {
				t.Fatalf("%s: %v", n.Title, err)
			}
		}
		server.mu.Lock()
		var replaces []uint32
		for _, c := range server.calls {
			replaces = append(replaces, c.Replaces)
		}
		server.mu.Unlock()
		if want := []uint32{0, 7, 0, 0}; !reflect.DeepEqual(replaces, want) {
			t.Errorf("the calls carried replaces_id %v; want %v", replaces, want)
		}
		owner := conn.Names()[0]
		for key, id := range map[string]string{"a-11111111": "8", "a-22222222": "9", "a": "10"} {
			if b, err := os.ReadFile(filepath.Join(state, "desktop", key+".id")); err != nil || string(b) != id+" "+owner {
				t.Errorf("<state>/desktop/%s.id holds %q (%v); want %q", key, b, err, id+" "+owner)
			}
		}
		entries, err := os.ReadDir(filepath.Join(state, "desktop"))
		if err != nil || len(entries) != 3 {
			t.Errorf("<state>/desktop holds %v (%v); want the three keys' files", entries, err)
		}
		for _, e := range entries {
			if strings.Contains(e.Name(), "alpha") || strings.Contains(e.Name(), "beta") {
				t.Errorf("<state>/desktop/%s names a project", e.Name())
			}
		}
	})

	t.Run("SPEC-Alert-001-AC-31 an Agent's next notification replaces its last one", func(t *testing.T) {
		address := privateBus(t)
		conn, err := dbus.Connect(address)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		server := &notifications{next: 6} // the ids will be 7, 8, 9
		if err := conn.Export(server, "/org/freedesktop/Notifications", "org.freedesktop.Notifications"); err != nil {
			t.Fatal(err)
		}
		if reply, err := conn.RequestName("org.freedesktop.Notifications", dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
			t.Fatalf("the fake notification service didn't get its name: %v, %v", reply, err)
		}
		state := filepath.Join(t.TempDir(), "José Núñez", "agentbell") // not there yet
		vars := map[string]string{"DBUS_SESSION_BUS_ADDRESS": address}
		got := desktop.Select("linux", false, state, func(name string) string { return vars[name] }, noPrograms, os.Stat)
		if len(got) != 1 || got[0].Name() != "D-Bus" {
			t.Fatalf("selected %q; want [D-Bus]", names(got))
		}

		for _, n := range []desktop.Notification{
			{Key: "a", Title: "A: finished", Body: "The agent finished its turn."},
			{Key: "a", Title: "A: needs your input", Body: "Allow <b>rm</b> & more?"},
			{Key: "b", Title: "B: error", Body: "The agent stopped with an error."},
		} {
			if err := got[0].Show(t.Context(), n); err != nil {
				t.Fatalf("%s: %v", n.Title, err)
			}
		}

		one := byte(1)
		want := []call{
			{"AgentBell", 0, "", "A: finished", "The agent finished its turn.", []string{}, one, -1},
			{"AgentBell", 7, "", "A: needs your input", "Allow &lt;b&gt;rm&lt;/b&gt; &amp; more?", []string{}, one, -1},
			{"AgentBell", 0, "", "B: error", "The agent stopped with an error.", []string{}, one, -1},
		}
		server.mu.Lock()
		calls := server.calls
		server.mu.Unlock()
		if !reflect.DeepEqual(calls, want) {
			t.Errorf("the service was called as\n%+v\nwant\n%+v", calls, want)
		}
		// The id is kept with the service that gave it: its unique name on the bus.
		owner := conn.Names()[0]
		for agent, id := range map[string]string{"a": "8", "b": "9"} {
			if b, err := os.ReadFile(filepath.Join(state, "desktop", agent+".id")); err != nil || string(b) != id+" "+owner {
				t.Errorf("<state>/desktop/%s.id holds %q (%v); want %q", agent, b, err, id+" "+owner)
			}
		}

		// Without an Agent there is nothing to replace, and nothing to remember.
		if err := got[0].Show(t.Context(), desktop.Notification{Title: "AgentBell: finished", Body: "x"}); err != nil {
			t.Fatal(err)
		}
		if entries, err := os.ReadDir(filepath.Join(state, "desktop")); err != nil || len(entries) != 2 {
			t.Errorf("<state>/desktop holds %v (%v); want the two Agents' files only", entries, err)
		}

		// Another notification service takes over (a new login, a restart): its ids start again,
		// and an id of the old one may now be some other program's notification.
		_ = conn.Close()
		next, err := dbus.Connect(address)
		if err != nil {
			t.Fatal(err)
		}
		defer next.Close()
		restarted := &notifications{next: 40}
		if err := next.Export(restarted, "/org/freedesktop/Notifications", "org.freedesktop.Notifications"); err != nil {
			t.Fatal(err)
		}
		if reply, err := next.RequestName("org.freedesktop.Notifications", dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
			t.Fatalf("the second fake notification service didn't get its name: %v, %v", reply, err)
		}
		for range 2 {
			if err := got[0].Show(t.Context(), desktop.Notification{Key: "a", Title: "A: finished", Body: "x"}); err != nil {
				t.Fatal(err)
			}
		}
		restarted.mu.Lock()
		calls = restarted.calls
		restarted.mu.Unlock()
		if len(calls) != 2 || calls[0].Replaces != 0 || calls[1].Replaces != 41 {
			t.Errorf("the new service was called as %+v; want replaces_id 0, then 41: the old service's id 8 is not used", calls)
		}
	})
}

// fakeTray is the running Tray's ShowNotification (SPEC-Tray-001 D9): it answers as told and notes
// what it got.
type fakeTray struct {
	mu     sync.Mutex
	answer string // "true", "false" or "never"
	calls  [][]string
}

func (f *fakeTray) ShowNotification(title, body, key, session string) (bool, *dbus.Error) {
	f.mu.Lock()
	f.calls = append(f.calls, []string{title, body, key, session})
	answer := f.answer
	f.mu.Unlock()
	if answer == "never" {
		time.Sleep(5 * time.Second)
	}
	return answer == "true", nil
}

func TestBusThroughTray(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-62 the running Tray shows the notification and otherwise the service does", func(t *testing.T) {
		address := privateBus(t)
		conn, err := dbus.Connect(address)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		server := &notifications{}
		if err := conn.Export(server, "/org/freedesktop/Notifications", "org.freedesktop.Notifications"); err != nil {
			t.Fatal(err)
		}
		if reply, err := conn.RequestName("org.freedesktop.Notifications", dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
			t.Fatalf("the fake notification service didn't get its name: %v, %v", reply, err)
		}
		trayConn, err := dbus.Connect(address)
		if err != nil {
			t.Fatal(err)
		}
		defer trayConn.Close()
		tray := &fakeTray{answer: "true"}
		if err := trayConn.ExportMethodTable(map[string]any{"ShowNotification": tray.ShowNotification},
			"/io/github/astro05/AgentBell/Tray", "io.github.astro05.AgentBell.Tray1"); err != nil {
			t.Fatal(err)
		}
		if reply, err := trayConn.RequestName("io.github.astro05.AgentBell.Tray", dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
			t.Fatalf("the fake Tray didn't get its name: %v, %v", reply, err)
		}

		vars := map[string]string{"DBUS_SESSION_BUS_ADDRESS": address}
		notifiers := desktop.Select("linux", false, t.TempDir(), func(name string) string { return vars[name] }, noPrograms, os.Stat)
		n := desktop.Notification{Key: "a-11111111", Title: "A · alpha: needs your input", Body: "Allow <rm>?", Session: "0123456789abcdef"}
		notifies := func() int {
			server.mu.Lock()
			defer server.mu.Unlock()
			return len(server.calls)
		}

		if got := desktop.Show(t.Context(), notifiers, n); got.Outcome != "notification-shown:tray" || got.Notifier != "tray" {
			t.Errorf("the Tray says true: %+v; want notification-shown:tray", got)
		}
		tray.mu.Lock()
		calls := tray.calls
		tray.mu.Unlock()
		if want := []string{n.Title, "Allow &lt;rm&gt;?", n.Key, n.Session}; len(calls) != 1 || !reflect.DeepEqual(calls[0], want) {
			t.Errorf("ShowNotification got %q; want %q", calls, want)
		}
		if notifies() != 0 {
			t.Error("Notify was called although the Tray showed the notification")
		}

		for i, answer := range []string{"false", "never", "absent"} {
			tray.mu.Lock()
			tray.answer = answer
			tray.mu.Unlock()
			if answer == "absent" {
				if _, err := trayConn.ReleaseName("io.github.astro05.AgentBell.Tray"); err != nil {
					t.Fatal(err)
				}
			}
			start := time.Now()
			got := desktop.Show(t.Context(), notifiers, n)
			if got.Outcome != "notification-shown:D-Bus" || notifies() != i+1 {
				t.Errorf("the Tray %s: %+v, %d Notify calls; want notification-shown:D-Bus by Notify", answer, got, notifies())
			}
			if took := time.Since(start); took > 3*time.Second {
				t.Errorf("the Tray %s: it took %v; want the Tray given 2 s at most", answer, took)
			}
		}
	})
}

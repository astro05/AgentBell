// SPDX-License-Identifier: MIT

package desktop

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// The desktop's notification service (the freedesktop.org Desktop Notifications specification).
const (
	notifyService = "org.freedesktop.Notifications"
	notifyPath    = "/org/freedesktop/Notifications"
	notifyMethod  = notifyService + ".Notify"

	urgencyNormal = byte(1)
	expireDefault = int32(-1) // as long as the desktop shows any notification

	// The running Tray's own service (SPEC-Tray-001 D9): it shows a notification whose click is
	// Go to.
	trayService = "io.github.astro05.AgentBell.Tray"
	trayPath    = "/io/github/astro05/AgentBell/Tray"
	trayMethod  = "io.github.astro05.AgentBell.Tray1.ShowNotification"
	trayWait    = 2 * time.Second
)

// busNotifier is the notifier that talks to the desktop's notification service over the D-Bus
// session bus at address. Under stateDir it remembers the id of each Agent's last notification,
// and which service gave it.
func busNotifier(address, stateDir string) Notifier { return bus{address: address, stateDir: stateDir} }

type bus struct{ address, stateDir string }

func (bus) Name() string { return "D-Bus" }

func (b bus) Show(ctx context.Context, n Notification) error {
	_, err := b.showVia(ctx, n)
	return err
}

// showVia shows n, through the running Tray when there is one (D25: then a click is Go to), else
// with the notification service itself; it names which: "tray" or "D-Bus".
func (b bus) showVia(ctx context.Context, n Notification) (string, error) {
	// A connection of its own, to the address Select found: the library's shared one would
	// read the environment again.
	conn, err := dbus.Connect(b.address, dbus.WithContext(ctx))
	if err != nil {
		return "", err
	}
	defer conn.Close() //nolint:errcheck // the call below has its answer by now
	if viaTray(ctx, conn, n) {
		return "tray", nil
	}

	// An id means something to the service that gave it, and to no other: after a new login or
	// a restart, the same number may be another program's notification.
	service := owner(ctx, conn)
	var id uint32
	err = conn.Object(notifyService, notifyPath).CallWithContext(ctx, notifyMethod, 0,
		appName,
		b.last(n.Key, service), // replaces_id: the last notification of this replacement key, or 0
		"",                     // no icon
		n.Title,
		Markup(n.Body),
		[]string{}, // no actions
		map[string]dbus.Variant{"urgency": dbus.MakeVariant(urgencyNormal)},
		expireDefault,
	).Store(&id)
	if err != nil {
		return "", err
	}
	if service == "" {
		service = owner(ctx, conn) // the call above started the service
	}
	b.remember(n.Key, id, service)
	return b.Name(), nil
}

// viaTray asks the running Tray to show n, within 2 s and the time left; false when no Tray runs,
// it says no, fails or doesn't answer: the notification service is asked then.
func viaTray(ctx context.Context, conn *dbus.Conn, n Notification) bool {
	var running bool
	if err := conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.NameHasOwner", 0, trayService).Store(&running); err != nil || !running {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, trayWait)
	defer cancel()
	session := n.Session
	if !isSessionKey(session) {
		session = ""
	}
	var shown bool
	err := conn.Object(trayService, trayPath).CallWithContext(ctx, trayMethod, 0, n.Title, Markup(n.Body), n.Key, session).Store(&shown)
	return err == nil && shown
}

// owner returns the unique name on the bus of the notification service that is running now; ""
// when none is (the bus starts one on the first call) or the bus doesn't say.
func owner(ctx context.Context, conn *dbus.Conn) string {
	var name string
	if err := conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, notifyService).Store(&name); err != nil {
		return ""
	}
	return name
}

// idFile is where the id of agentID's last notification is kept; "" when there is no place for
// it: no Agent, no state folder, or an ID that is no file name.
func (b bus) idFile(agentID string) string {
	if agentID == "" || b.stateDir == "" || filepath.Base(agentID) != agentID {
		return ""
	}
	return filepath.Join(b.stateDir, "desktop", agentID+".id")
}

// last returns the id of agentID's last notification if service gave it, else 0. The file holds
// "<id> <service>".
func (b bus) last(agentID, service string) uint32 {
	text, err := os.ReadFile(b.idFile(agentID))
	if err != nil {
		return 0
	}
	number, from, _ := strings.Cut(string(text), " ")
	if service == "" || from != service {
		return 0
	}
	id, err := strconv.ParseUint(number, 10, 32)
	if err != nil {
		return 0
	}
	return uint32(id)
}

// remember keeps id as the last notification that service showed for agentID. If it can't, the
// next notification doesn't replace this one: no reason to call the notification failed.
func (b bus) remember(agentID string, id uint32, service string) {
	file := b.idFile(agentID)
	if file == "" || service == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return
	}
	// Written whole and then renamed: another Alert of the same Agent never reads half of it.
	whole := file + ".new"
	if err := os.WriteFile(whole, []byte(strconv.FormatUint(uint64(id), 10)+" "+service), 0o600); err != nil {
		return
	}
	if err := os.Rename(whole, file); err != nil {
		_ = os.Remove(whole)
	}
}

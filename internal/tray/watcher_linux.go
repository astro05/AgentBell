// SPDX-License-Identifier: MIT

package tray

import "github.com/godbus/dbus/v5"

// watcherPresent reports whether the session bus has a StatusNotifierWatcher.
func watcherPresent() bool {
	conn, err := dbus.SessionBusPrivate()
	if err != nil {
		return false
	}
	defer conn.Close() //nolint:errcheck // the watch is over
	if conn.Auth(nil) != nil || conn.Hello() != nil {
		return false
	}
	var owned bool
	err = conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&owned)
	return err == nil && owned
}

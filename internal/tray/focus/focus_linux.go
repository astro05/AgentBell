// SPDX-License-Identifier: MIT

package focus

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/godbus/dbus/v5"
)

// nativeCalls are the calls of this OS: Konsole's D-Bus interface.
type nativeCalls struct{}

func (nativeCalls) consoleWindow([]int) error         { return errNotHere }
func (nativeCalls) appWindow(string, []int) error     { return errNotHere }
func (nativeCalls) terminalTab([]int) error           { return errNotHere }
func (nativeCalls) terminalWindow([]int) error        { return errNotHere }
func (nativeCalls) editorWindow(string, string) error { return errNotHere }

// konsole makes the session the current one of the first Konsole window that has it
// (setCurrentSession takes the session's number, the end of KONSOLE_DBUS_SESSION).
func (nativeCalls) konsole(service, session string) error {
	n, err := strconv.Atoi(session[strings.LastIndexByte(session, '/')+1:])
	if err != nil || !strings.HasPrefix(session, "/Sessions/") {
		return errors.New("KONSOLE_DBUS_SESSION isn't a Konsole session")
	}
	conn, err := dbus.SessionBusPrivate()
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // a private connection, closed after its one call
	if err := conn.Auth(nil); err != nil {
		return err
	}
	if err := conn.Hello(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), callWait)
	defer cancel()
	last := errors.New("no Konsole window has that session")
	for w := 1; w <= 16 && ctx.Err() == nil; w++ {
		obj := conn.Object(service, dbus.ObjectPath("/Windows/"+strconv.Itoa(w)))
		call := obj.CallWithContext(ctx, "org.kde.konsole.Window.setCurrentSession", 0, int32(n))
		if call.Err == nil {
			return nil
		}
		last = call.Err
	}
	return last
}

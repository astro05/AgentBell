// SPDX-License-Identifier: MIT

package desktop

import (
	"context"
	"fmt"
	"io/fs"
	"strings"

	"github.com/astro05/AgentBell/internal/platform"
)

// Notification is one Desktop notification to show.
type Notification struct {
	Key   string // the replacement key (SPEC-Alert-001 §3.1): one with the same key takes this one's place; "" for none
	Title string
	Body  string
	// Session is the key of the Agent's Session: a click on the notification goes to it where
	// the OS allows (D25: Windows by the agentbell: URL, Linux through the running Tray); "" for
	// none.
	Session string
}

// LaunchURL is the URL a click on a notification of the Session key opens (SPEC-Tray-001 EC-17).
func LaunchURL(session string) string { return "agentbell:go?session=" + session }

// isSessionKey reports whether s is a Session key: 16 lower-case hex characters.
func isSessionKey(s string) bool {
	if len(s) != 16 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Notifier shows a Desktop notification with one of the OS's own facilities.
type Notifier interface {
	Name() string // "toast", "PowerShell", "osascript", "D-Bus", "notify-send", "powershell.exe"
	Show(ctx context.Context, n Notification) error
}

// appName is how AgentBell names itself to the OS's notification service.
const appName = "AgentBell"

// Select returns the notifiers that can work on this machine right now, in the order to try them
// (SPEC-Alert-001 §3.1 "Usable notifiers"). Everything it reads from the system comes in as an
// argument, so each OS's rules can be checked on any OS. stateDir is where a notifier keeps
// what it must remember between two notifications.
//
// The text of a Notification reaches a program only as arguments of its own, never as part of a
// script or a command line (INV-06).
func Select(goos string, wsl bool, stateDir string, getenv func(string) string,
	lookPath func(string) (string, error), stat func(string) (fs.FileInfo, error)) []Notifier {
	exists := func(path string) bool {
		_, err := stat(path)
		return err == nil
	}
	var notifiers []Notifier
	onPath := func(name string, argv func(path string, n Notification) []string) {
		if path, err := lookPath(name); err == nil {
			notifiers = append(notifiers, program{name: name, argv: func(n Notification) []string { return argv(path, n) }})
		}
	}
	switch goos {
	case "windows":
		notifiers = append(notifiers, toastNotifier())
		// Windows PowerShell 5.1 by its full path: the one that is part of Windows, not a
		// "powershell" that happens to be first on PATH.
		if root := getenv("SystemRoot"); root != "" {
			if path := root + `\System32\WindowsPowerShell\v1.0\powershell.exe`; exists(path) {
				notifiers = append(notifiers, program{name: "PowerShell", prepare: clickable, argv: func(n Notification) []string {
					return append([]string{path}, powerShellArgs(n)...)
				}})
			}
		}
	case "darwin":
		onPath("osascript", func(path string, n Notification) []string {
			return []string{path, "-e", "on run argv", "-e", "display notification (item 2 of argv) with title (item 1 of argv)", "-e", "end run", n.Title, n.Body}
		})
	case "linux":
		if wsl {
			// The toast of the Windows host's Windows PowerShell, under its own app ID (D8).
			if path := platform.HostPowerShell(lookPath, stat); path != "" {
				// Not clickable: the agentbell: URL would have to start a Linux program.
				notifiers = append(notifiers, program{name: "powershell.exe", prepare: withoutSession, argv: func(n Notification) []string {
					return append([]string{path}, powerShellArgs(n)...)
				}})
			}
			break
		}
		address := getenv("DBUS_SESSION_BUS_ADDRESS")
		if runtimeDir := getenv("XDG_RUNTIME_DIR"); address == "" && runtimeDir != "" && exists(runtimeDir+"/bus") {
			address = "unix:path=" + runtimeDir + "/bus"
		}
		if address != "" {
			notifiers = append(notifiers, busNotifier(address, stateDir))
		}
		onPath("notify-send", func(path string, n Notification) []string {
			// notify-send hands its body to the same D-Bus call, where it is markup too.
			return []string{path, "--app-name=" + appName, "--", n.Title, Markup(n.Body)}
		})
	}
	return notifiers
}

// program is a notifier that is a program. argv gives its path and arguments for a Notification;
// prepare, when there is one, readies the Notification first.
type program struct {
	name    string
	argv    func(n Notification) []string
	prepare func(n Notification) Notification
}

func (p program) Name() string { return p.name }

func (p program) Show(ctx context.Context, n Notification) error {
	if p.prepare != nil {
		n = p.prepare(n)
	}
	code, err := platform.RunBounded(ctx, p.argv(n), platform.RunOptions{})
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("%s exited with code %d", p.name, code)
	}
	return nil
}

// Markup returns body as the markup that the body of a D-Bus notification is: three characters
// have a meaning there, and are written as their entities.
func Markup(body string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(body)
}

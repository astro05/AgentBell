// SPDX-License-Identifier: MIT

package desktop

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"strings"

	"git.sr.ht/~jackmordaunt/go-toast/v2/wintoast"
	"golang.org/x/sys/windows/registry"
)

// The app ID under which Windows shows AgentBell's toasts, and where its name is kept. Windows
// wants the ID registered for the user before the first toast.
const (
	toastAppID = "astro05.AgentBell"
	appIDsKey  = `Software\Classes\AppUserModelId`
)

// schemeKey is where the agentbell: URL scheme is registered for the user (D25); tests use a key
// of their own. executable is this program's path, for the scheme's command.
var (
	schemeKey  = `Software\Classes\agentbell`
	executable = os.Executable
)

// ActivatorCLSID is the COM class that takes the clicks on AgentBell's toasts (D26): the Tray
// serves it while it runs (SPEC-Tray-001 D24), and Windows starts this program's go command for
// it otherwise. classKey is where it is registered for the user; tests use a key of their own.
const ActivatorCLSID = "{50BC79F7-A2ED-4168-BBD3-A9646E65A7A3}"

var classKey = `Software\Classes\CLSID\` + ActivatorCLSID

// toast shows a Notification through the Windows Runtime, in this process. send is the call into
// Windows; a test puts its own in its place.
type toast struct {
	appID string
	send  func(appID, xml string) error
}

func toastNotifier() Notifier { return newToast(toastAppID, sendToast) }

func newToast(appID string, send func(appID, xml string) error) Notifier {
	return toast{appID: appID, send: send}
}

// sendToast never takes go-toast's own PowerShell fallback: that one writes the toast's text
// into a script (INV-06). AgentBell's fallback is the PowerShell notifier.
func sendToast(appID, xml string) error { return wintoast.Push(appID, xml) }

func (toast) Name() string { return "toast" }

func (t toast) Show(ctx context.Context, n Notification) error {
	if err := register(t.appID); err != nil {
		return fmt.Errorf("register the app ID: %w", err)
	}
	n = clickable(n)
	// A click goes straight to the Tray, or to a go command Windows starts, when the activator
	// can be registered; otherwise it opens the agentbell: URL (D26).
	activation := "protocol"
	if n.Session != "" && registerActivator(t.appID) == nil {
		activation = "foreground"
	}
	// Windows gives no way to stop the call, so it is left behind when ctx ends first. The
	// process is about to exit then.
	done := make(chan error, 1)
	go func() { done <- t.send(t.appID, toastDocument(n, activation)) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// toastDocument returns n as the XML of a toast: toastXML with its two texts filled in. The
// texts are escaped, so nothing in them is markup.
func toastDocument(n Notification, activation string) string {
	text := func(s string) string {
		var b strings.Builder
		_ = xml.EscapeText(&b, []byte(s)) // a strings.Builder doesn't fail
		return "<text>" + b.String() + "</text>"
	}
	return strings.Replace(toastXMLWith(n.Session, activation), "<text/><text/>", text(n.Title)+text(n.Body), 1)
}

// register gives appID its name in the registry, once: a name that is already there is left as
// it is, whatever it says.
func register(appID string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, appIDsKey+`\`+appID, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	if _, _, err := key.GetStringValue("DisplayName"); err == nil {
		return key.Close()
	}
	// No name yet: a new key, or one whose name couldn't be written the last time.
	return errors.Join(key.SetStringValue("DisplayName", appName), key.Close())
}

// removeRegistration deletes what register wrote for appID. Nothing to delete is not an error.
func removeRegistration(appID string) error {
	err := registry.DeleteKey(registry.CURRENT_USER, appIDsKey+`\`+appID)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}

// RemoveAppRegistration deletes the app ID and the agentbell: URL scheme that Desktop
// notifications registered for this user. It is safe to call when there are none.
func RemoveAppRegistration() error { return removeAll(toastAppID) }

func removeAll(appID string) error {
	return errors.Join(removeRegistration(appID), removeScheme(), removeActivator())
}

// registerActivator makes ActivatorCLSID the activator of appID's toasts, and has Windows start
// this program's go command for it when no process serves it (it adds -Embedding). Values that
// are already right are left as they are.
func registerActivator(appID string) error {
	if classKey == "" {
		return errors.New("no activator")
	}
	exe, err := executable()
	if err != nil {
		return err
	}
	set := func(path, name, value string) error {
		key, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.QUERY_VALUE|registry.SET_VALUE)
		if err != nil {
			return err
		}
		if got, _, err := key.GetStringValue(name); err == nil && got == value {
			return key.Close()
		}
		return errors.Join(key.SetStringValue(name, value), key.Close())
	}
	return errors.Join(
		set(classKey+`\LocalServer32`, "", `"`+exe+`" go`),
		set(appIDsKey+`\`+appID, "CustomActivator", ActivatorCLSID),
	)
}

// removeActivator deletes the class's keys, the deepest first; the app ID's CustomActivator goes
// with the app ID. None is not an error.
func removeActivator() error {
	if classKey == "" {
		return nil
	}
	for _, sub := range []string{`\LocalServer32`, ""} {
		if err := registry.DeleteKey(registry.CURRENT_USER, classKey+sub); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
	}
	return nil
}

// clickable is n ready to be shown with its click action: the agentbell: URL scheme registered
// for this program first. When it can't be, n is shown without one (§3.2: the Card is the way
// back).
func clickable(n Notification) Notification {
	if n.Session == "" {
		return n
	}
	if !isSessionKey(n.Session) || registerScheme() != nil {
		n.Session = ""
	}
	return n
}

// schemeCommand is the command the scheme runs: this program's go command with the URL.
func schemeCommand() (string, error) {
	exe, err := executable()
	if err != nil {
		return "", err
	}
	return `"` + exe + `" go "%1"`, nil
}

// registerScheme registers the agentbell: URL scheme under HKCU with this program's command. A
// scheme that already has it is left as it is; one with another command (the program moved) is
// rewritten.
func registerScheme() error {
	command, err := schemeCommand()
	if err != nil {
		return err
	}
	commandKey := schemeKey + `\shell\open\command`
	if key, err := registry.OpenKey(registry.CURRENT_USER, commandKey, registry.QUERY_VALUE); err == nil {
		got, _, err := key.GetStringValue("")
		_ = key.Close()
		if err == nil && got == command {
			return nil
		}
	}
	root, _, err := registry.CreateKey(registry.CURRENT_USER, schemeKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	if err := errors.Join(root.SetStringValue("", "URL:AgentBell"), root.SetStringValue("URL Protocol", ""), root.Close()); err != nil {
		return err
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, commandKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	return errors.Join(key.SetStringValue("", command), key.Close())
}

// removeScheme deletes the scheme's keys, the deepest first. None is not an error.
func removeScheme() error {
	for _, sub := range []string{`\shell\open\command`, `\shell\open`, `\shell`, ""} {
		if err := registry.DeleteKey(registry.CURRENT_USER, schemeKey+sub); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
	}
	return nil
}

// SchemeState is the state of the agentbell: URL scheme, for doctor: "registered", "not
// registered" (it is registered with the first clickable notification), or what is wrong.
func SchemeState() string {
	key, err := registry.OpenKey(registry.CURRENT_USER, schemeKey+`\shell\open\command`, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "not registered"
	}
	if err != nil {
		return "can't be read: " + err.Error()
	}
	defer func() { _ = key.Close() }()
	got, _, err := key.GetStringValue("")
	want, wantErr := schemeCommand()
	switch {
	case err != nil:
		return "not registered"
	case wantErr == nil && !strings.EqualFold(got, want):
		return "registered for another program: " + got
	}
	return "registered"
}

// AppIDState is the state of the toast app ID, for doctor: "registered", "not registered" (it is
// registered with the first toast), or why it can't be told.
func AppIDState() string { return appIDState(toastAppID) }

func appIDState(appID string) string {
	key, err := registry.OpenKey(registry.CURRENT_USER, appIDsKey+`\`+appID, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "not registered"
	}
	if err != nil {
		return "can't be read: " + err.Error()
	}
	defer func() { _ = key.Close() }()
	if _, _, err := key.GetStringValue("DisplayName"); err != nil {
		return "not registered"
	}
	return "registered"
}

// SPDX-License-Identifier: MIT

package desktop

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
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
	// Windows gives no way to stop the call, so it is left behind when ctx ends first. The
	// process is about to exit then.
	done := make(chan error, 1)
	go func() { done <- t.send(t.appID, toastDocument(n)) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// toastDocument returns n as the XML of a toast: toastXML with its two texts filled in. The
// texts are escaped, so nothing in them is markup.
func toastDocument(n Notification) string {
	text := func(s string) string {
		var b strings.Builder
		_ = xml.EscapeText(&b, []byte(s)) // a strings.Builder doesn't fail
		return "<text>" + b.String() + "</text>"
	}
	return strings.Replace(toastXML, "<text/><text/>", text(n.Title)+text(n.Body), 1)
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

// RemoveAppRegistration deletes the app ID that Desktop notifications registered for this user.
// It is safe to call when there is none.
func RemoveAppRegistration() error { return removeRegistration(toastAppID) }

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

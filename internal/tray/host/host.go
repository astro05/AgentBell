// SPDX-License-Identifier: MIT

// Package host shows the Tray icon and its menu in the tray of each OS (SPEC-Tray-001 §2.1):
// Windows through shell32 and user32, Linux through StatusNotifierItem and com.canonical.dbusmenu
// on D-Bus, macOS through AppKit (purego). It knows nothing of Sessions: the tray package hands
// it what to show and gets the clicks back.
package host

import (
	"context"
	"errors"
	"image"
)

// Item is one entry of the menu.
type Item struct {
	ID        int    // what Clicked gets; 0 for an entry that can't be clicked
	Label     string // "" with Separator
	Disabled  bool
	Checkable bool // shows a check mark when Checked
	Checked   bool
	Separator bool
	Children  []Item // a submenu
	// Image is drawn before the label, in the size the OS asks for, where the host can show
	// one (Windows, macOS); nil for none. A Card row's state dot (SPEC-Tray-001 D14).
	Image func(size int) *image.NRGBA
}

// Look is everything the host shows.
type Look struct {
	Icon func(size int) *image.NRGBA // the icon, badge drawn, in a size the OS asks for
	// Glyph is the icon as the Windows taskbar shows it, in colours that suit it (light: a light
	// taskbar); nil: Icon (SPEC-Tray-001 D16).
	Glyph func(size int, light bool) *image.NRGBA
	// Counts are icons shown beside the icon, in order, where the host can (Windows: the
	// running, waiting and done counts of D16); the others show none.
	Counts  []Side
	Title   string // macOS: the text next to the icon (the waiting count)
	Tooltip string
	Menu    []Item
}

// Side is an icon beside the main one, with its own tooltip; a click on it opens the menu.
type Side struct {
	Icon    func(size int) *image.NRGBA
	Tooltip string
}

// Events are what the host tells the Tray.
type Events struct {
	Clicked func(id int) // a menu item was chosen; runs off the host's own thread
	Opening func()       // the menu is about to open: the Tray may refresh it first
}

// Host is the OS tray.
type Host interface {
	// Run shows the icon with look and runs until ctx ends or Quit. It returns
	// ErrUnavailable (wrapped, with the reason) when the OS has no tray to show it in.
	Run(ctx context.Context, look Look, ev Events, ready func()) error
	// Show replaces what the icon shows; safe from any goroutine.
	Show(look Look)
}

// ErrUnavailable is a machine with no tray to show the icon in (E_TRAY_UNAVAILABLE).
var ErrUnavailable = errors.New("there is no tray to show the AgentBell icon in")

// Unavailable is ErrUnavailable with its reason, and, on Linux, the hint.
type Unavailable struct {
	Reason string
	Hint   string
}

func (u *Unavailable) Error() string { return ErrUnavailable.Error() + " (" + u.Reason + ")" }
func (u *Unavailable) Unwrap() error { return ErrUnavailable }

// Notifier is a host that can show a clickable Desktop notification for the Tray (Linux, D9):
// a click calls back with the Session key.
type Notifier interface {
	ServeNotifications(goTo func(session string)) error
}

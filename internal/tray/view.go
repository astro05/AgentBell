// SPDX-License-Identifier: MIT

package tray

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/tray/focus"
)

// IconState is the colour of the Tray icon: grey, blue or amber, by the most urgent Session state.
type IconState string

// The Tray icon's states.
const (
	IconIdle    IconState = "idle"    // no Running or Waiting Session
	IconRunning IconState = "running" // at least one Running, none Waiting
	IconWaiting IconState = "waiting" // at least one Waiting
)

// View is what the host shows: a pure function of the Sessions, the Mute and the time.
type View struct {
	Icon                   IconState
	Muted                  bool   // a Mute of everything is in effect
	Badge                  string // the Waiting count: "" for 0, "1".."9", "9+"
	Tooltip                string
	Summary                string // the tooltip without its Mute part: the menu's header
	Running, Waiting, Done []Row

	// More holds how many rows each group left out (at most 20 are shown): running, waiting, done.
	More [3]int
	// MutedUntil is when the Mute of everything ends, as the menu header shows it; "" when none.
	MutedUntil string
}

// Row is one Session in the Card.
type Row struct {
	Key   string // the Session key
	State string // running, waiting, done or error: the colour of its dot (D14)
	Text  string // "Claude Code · api · Windows Terminal — waiting 4m"
	Old   bool   // Waiting for 5 min or more: marked "!" and listed first
	Error bool   // Session state error: marked "✗"
	Hint  string // Go to's expected level, when below pane: "(VS Code window)", "(app only)", "(can't bring forward)"
}

// The rules of the Card (§3.1).
const (
	rowMax     = 80              // runes in a row's text
	groupMax   = 20              // rows shown in a group
	oldWaiting = 5 * time.Minute // a Waiting row this old is marked and listed first
	longest    = 12 * time.Hour  // durations from here on read "12h+"
)

// BuildView turns the Sessions, the Mute and the time into what the host shows (§3.1). goos is
// the OS whose Go to methods give the rows' hints.
func BuildView(sessions []alert.Session, m alert.Mute, now time.Time, goos string) View {
	var v View
	var running, waiting, done []alert.Session
	for _, s := range sessions {
		switch s.Event {
		case alert.EventRunning:
			running = append(running, s)
		case alert.EventWaiting:
			waiting = append(waiting, s)
		case alert.EventDone, alert.EventError:
			done = append(done, s)
		}
	}
	old := func(s alert.Session) bool { return now.Sub(s.Since) >= oldWaiting }
	slices.SortStableFunc(running, func(a, b alert.Session) int { return a.Since.Compare(b.Since) })
	slices.SortStableFunc(waiting, func(a, b alert.Session) int {
		if oa, ob := old(a), old(b); oa != ob {
			if oa {
				return -1
			}
			return 1
		}
		return a.Since.Compare(b.Since)
	})
	slices.SortStableFunc(done, func(a, b alert.Session) int { return b.Since.Compare(a.Since) })

	row := func(s alert.Session) Row {
		return Row{
			Key:   s.Key,
			State: string(s.Event),
			Text:  rowText(s, now),
			Old:   s.Event == alert.EventWaiting && old(s),
			Error: s.Event == alert.EventError,
			Hint:  Hint(s, goos),
		}
	}
	group := func(list []alert.Session, more *int) []Row {
		var rows []Row
		for i, s := range list {
			if i == groupMax {
				*more = len(list) - groupMax
				break
			}
			rows = append(rows, row(s))
		}
		return rows
	}
	v.Running = group(running, &v.More[0])
	v.Waiting = group(waiting, &v.More[1])
	v.Done = group(done, &v.More[2])

	switch {
	case len(waiting) > 0:
		v.Icon = IconWaiting
	case len(running) > 0:
		v.Icon = IconRunning
	default:
		v.Icon = IconIdle
	}
	switch n := len(waiting); {
	case n == 0:
	case n <= 9:
		v.Badge = fmt.Sprint(n)
	default:
		v.Badge = "9+"
	}

	v.Tooltip = "AgentBell · no agents running"
	if len(running) > 0 || len(waiting) > 0 {
		v.Tooltip = fmt.Sprintf("AgentBell · %d running · %d waiting", len(running), len(waiting))
	}
	v.Summary = v.Tooltip
	if m.Muted("", now) {
		v.Muted = true
		v.MutedUntil = alert.ClockTime(m.Until, now)
		v.Tooltip += " · muted until " + v.MutedUntil
	} else if n := mutedProjects(m, now); n > 0 {
		v.Tooltip += fmt.Sprintf(" · %d project%s muted", n, plural(n))
	}
	return v
}

// mutedProjects counts the project Mutes in effect.
func mutedProjects(m alert.Mute, now time.Time) int {
	n := 0
	for _, p := range m.Projects {
		if now.Before(p.Until) {
			n++
		}
	}
	return n
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// rowText is a row's text: agent · project · terminal — state duration, at most 80 runes, the
// project cut first.
func rowText(s alert.Session, now time.Time) string {
	name := s.AgentName
	if name == "" {
		name = s.Agent
	}
	tail := ""
	if s.Terminal != "" {
		tail = " · " + s.Terminal
	} else if s.App != "" {
		tail = " · " + s.App // an Agent in a desktop app or an IDE (D27)
	}
	tail += " — " + string(s.Event) + " " + Duration(now.Sub(s.Since))
	project := s.Project
	if project == "" {
		return cut(name+tail, rowMax)
	}
	room := rowMax - utf8.RuneCountInString(name+" · "+tail)
	if room < 1 {
		return cut(name+tail, rowMax)
	}
	return name + " · " + cut(project, room) + tail
}

// cut shortens s to at most n runes, ending in "…" when it was longer.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// Duration is how long a Session has been in its state, as a row shows it: now, 4m, 1h 5m, 12h+.
// A negative time (the clock went back) reads now.
func Duration(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < longest:
		return fmt.Sprintf("%dh %dm", int(d/time.Hour), int(d%time.Hour/time.Minute))
	}
	return "12h+"
}

// Hint is the level Go to is expected to reach for s, when it is below pane (*Go to methods*).
func Hint(s alert.Session, goos string) string {
	id := func(name string) bool { return s.Focus.IDs[name] != "" }
	inApp := s.Terminal == "" && s.App != ""
	switch focus.TerminalName(s) {
	case "VS Code":
		if inApp {
			return "(" + s.App + " window)"
		}
		return "(VS Code window)"
	case "JetBrains":
		return "(JetBrains window)"
	case "WezTerm":
		if id("WEZTERM_PANE") {
			return ""
		}
	case "kitty":
		if id("KITTY_WINDOW_ID") {
			return ""
		}
	case "tmux":
		if id("TMUX_PANE") {
			return ""
		}
	}
	if inApp && goos != "linux" && focus.TerminalName(s) == "" {
		return "(app only)" // an app that is no editor: its window, whatever it shows (D27)
	}
	switch goos {
	case "windows":
		switch s.Terminal {
		case "", "Windows Terminal": // its own tab (D21)
			return ""
		}
		return "(app only)"
	case "darwin":
		switch {
		case (s.Terminal == "Terminal" || s.Terminal == "iTerm") && s.Focus.TTY != "":
			return ""
		case s.Terminal != "":
			return "(app only)"
		}
		return "(can't bring forward)"
	case "linux":
		switch {
		case s.Terminal == "Konsole" && id("KONSOLE_DBUS_SERVICE") && id("KONSOLE_DBUS_SESSION"):
			return ""
		case id("WINDOWID"):
			return "(window)"
		}
		return "(can't bring forward)"
	}
	return "(can't bring forward)"
}

// label is a row as the menu shows it: its marks, its text and its hint.
func (r Row) label() string {
	var b strings.Builder
	switch {
	case r.Error:
		b.WriteString("✗ ")
	case r.Old:
		b.WriteString("! ")
	}
	b.WriteString(r.Text)
	if r.Hint != "" {
		b.WriteString(" " + r.Hint)
	}
	return b.String()
}

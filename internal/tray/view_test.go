// SPDX-License-Identifier: MIT

package tray_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/platform"
	"github.com/astro05/AgentBell/internal/tray"
)

var t0 = time.Date(2026, 12, 18, 13, 0, 0, 0, time.UTC)

// session is a Session of Claude Code in api, in Windows Terminal, in state e since t0-ago.
func session(key string, e alert.Event, ago time.Duration) alert.Session {
	return alert.Session{
		Key: key, Agent: "claude-code", AgentName: "Claude Code", Event: e,
		Since: t0.Add(-ago), Updated: t0.Add(-ago),
		Project: "api", Place: "3fa9c2e1", Terminal: "Windows Terminal",
	}
}

func keyOf(n int) string { return fmt.Sprintf("%016x", n) }

func TestBuildView(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-03 icon, badge and tooltip follow the most urgent Session", func(t *testing.T) {
		var many []alert.Session
		for i := range 25 {
			many = append(many, session(keyOf(i), alert.EventWaiting, time.Duration(i)*time.Second))
		}
		for _, tc := range []struct {
			name     string
			sessions []alert.Session
			icon     tray.IconState
			badge    string
			tooltip  string
		}{
			{"none", nil, tray.IconIdle, "", "AgentBell · no agents running"},
			{"one running", []alert.Session{session(keyOf(1), alert.EventRunning, time.Minute)}, tray.IconRunning, "", "AgentBell · 1 running · 0 waiting"},
			{"running and waiting", []alert.Session{session(keyOf(1), alert.EventRunning, time.Minute), session(keyOf(2), alert.EventWaiting, time.Minute)},
				tray.IconWaiting, "1", "AgentBell · 1 running · 1 waiting"},
			{"25 waiting", many, tray.IconWaiting, "9+", "AgentBell · 0 running · 25 waiting"},
		} {
			v := tray.BuildView(tc.sessions, alert.Mute{}, t0, "windows")
			if v.Icon != tc.icon || v.Badge != tc.badge || v.Tooltip != tc.tooltip {
				t.Errorf("%s: %s %q %q; want %s %q %q", tc.name, v.Icon, v.Badge, v.Tooltip, tc.icon, tc.badge, tc.tooltip)
			}
		}
		v := tray.BuildView(many, alert.Mute{}, t0, "windows")
		if len(v.Waiting) != 20 || v.More[1] != 5 {
			t.Errorf("25 waiting: %d rows and %d more; want 20 and 5 (EC-05)", len(v.Waiting), v.More[1])
		}
		if v := tray.BuildView(nil, alert.Mute{}, t0, "windows"); len(v.Running)+len(v.Waiting)+len(v.Done) != 0 {
			t.Errorf("no Sessions: rows %v (EC-04)", v)
		}
	})

	t.Run("SPEC-Tray-001-AC-04 the groups' order and the rows' text", func(t *testing.T) {
		errored := session(keyOf(7), alert.EventError, time.Minute)
		v := tray.BuildView([]alert.Session{
			session(keyOf(1), alert.EventWaiting, 6*time.Minute),
			session(keyOf(2), alert.EventWaiting, 2*time.Minute),
			session(keyOf(3), alert.EventWaiting, 30*time.Minute),
			session(keyOf(4), alert.EventRunning, 12*time.Minute),
			session(keyOf(5), alert.EventRunning, time.Hour+5*time.Minute),
			session(keyOf(6), alert.EventDone, 3*time.Minute),
			errored,
		}, alert.Mute{}, t0, "windows")
		keys := func(rows []tray.Row) string {
			var out []string
			for _, r := range rows {
				mark := ""
				if r.Old {
					mark = "!"
				}
				if r.Error {
					mark = "✗"
				}
				out = append(out, r.Key[15:]+mark)
			}
			return strings.Join(out, " ")
		}
		if got := keys(v.Waiting); got != "3! 1! 2" {
			t.Errorf("Waiting = %s; want 3! 1! 2", got)
		}
		if got := keys(v.Running); got != "5 4" {
			t.Errorf("Running = %s; want 5 4", got)
		}
		if got := keys(v.Done); got != "7✗ 6" {
			t.Errorf("Done = %s; want 7✗ 6", got)
		}
		if got, want := v.Waiting[0].Text, "Claude Code · api · Windows Terminal — waiting 30m"; got != want {
			t.Errorf("text %q; want %q", got, want)
		}
		if got := v.Running[0].Text; !strings.HasSuffix(got, "running 1h 5m") {
			t.Errorf("text %q; want it to end in running 1h 5m", got)
		}
	})

	t.Run("SPEC-Tray-001-AC-05 a Mute shows in the tooltip", func(t *testing.T) {
		local := time.Date(2026, 12, 18, 13, 0, 0, 0, time.Local)
		for _, tc := range []struct {
			mute  alert.Mute
			muted bool
			tail  string
		}{
			{alert.Mute{Until: time.Date(2026, 12, 18, 14, 30, 0, 0, time.Local)}, true, " · muted until 14:30"},
			{alert.Mute{Until: time.Date(2026, 12, 19, 8, 0, 0, 0, time.Local)}, true, " · muted until tomorrow 08:00"},
			{alert.Mute{Projects: []alert.ProjectMute{{Place: "aaaaaaaa", Until: local.Add(time.Hour)}, {Place: "bbbbbbbb", Until: local.Add(time.Hour)}}}, false, " · 2 projects muted"},
		} {
			v := tray.BuildView(nil, tc.mute, local, "windows")
			if v.Muted != tc.muted || !strings.HasSuffix(v.Tooltip, tc.tail) {
				t.Errorf("Muted %v, tooltip %q; want %v and a tooltip ending in %q", v.Muted, v.Tooltip, tc.muted, tc.tail)
			}
		}
	})

	t.Run("SPEC-Tray-001-AC-06 a row is at most 80 runes, the project cut first, and never negative", func(t *testing.T) {
		long := session(keyOf(1), alert.EventWaiting, time.Minute)
		long.Project = strings.Repeat("p", 70)
		bare := session(keyOf(2), alert.EventRunning, -time.Hour) // the clock is an hour behind
		bare.Project, bare.Terminal = "", ""
		v := tray.BuildView([]alert.Session{long, bare}, alert.Mute{}, t0, "windows")
		text := v.Waiting[0].Text
		if utf8.RuneCountInString(text) > 80 || !strings.Contains(text, "…") || !strings.HasSuffix(text, " · Windows Terminal — waiting 1m") {
			t.Errorf("long row %q (%d runes)", text, utf8.RuneCountInString(text))
		}
		if got, want := v.Running[0].Text, "Claude Code — running now"; got != want {
			t.Errorf("bare row %q; want %q (EC-10)", got, want)
		}
	})

	t.Run("SPEC-Tray-001-AC-14 each row's hint is the level Go to can reach", func(t *testing.T) {
		console := session(keyOf(1), alert.EventWaiting, time.Minute)
		console.Terminal = ""
		wt := session(keyOf(2), alert.EventWaiting, time.Minute)
		vscode := session(keyOf(3), alert.EventWaiting, time.Minute)
		vscode.Terminal = "VS Code"
		gnome := session(keyOf(4), alert.EventWaiting, time.Minute)
		gnome.Terminal = ""
		wez := session(keyOf(5), alert.EventWaiting, time.Minute)
		wez.Terminal, wez.Focus.IDs = "WezTerm", map[string]string{"WEZTERM_PANE": "3"}
		panel := session(keyOf(6), alert.EventWaiting, time.Minute) // VS Code's own Agent panel
		panel.Terminal, panel.Focus.Chain = "", []platform.Proc{{PID: 7, Exe: `C:\VS Code\Code.exe`}}
		for _, tc := range []struct {
			s    alert.Session
			goos string
			want string
		}{
			{console, "windows", ""},
			{panel, "windows", "(VS Code window)"},
			{wt, "windows", ""},
			{vscode, "windows", "(VS Code window)"},
			{gnome, "linux", "(can't bring forward)"},
			{wez, "linux", ""},
		} {
			if got := tray.Hint(tc.s, tc.goos); got != tc.want {
				t.Errorf("%s on %s: hint %q; want %q", tc.s.Terminal, tc.goos, got, tc.want)
			}
		}
	})

	t.Run("SPEC-Tray-001-AC-50 a Session in an app or IDE is named by its app", func(t *testing.T) {
		in := func(n int, app string, chain ...string) alert.Session {
			s := session(keyOf(n), alert.EventWaiting, time.Minute)
			s.Terminal, s.App = "", app
			for i, exe := range chain {
				s.Focus.Chain = append(s.Focus.Chain, platform.Proc{PID: 10 + i, Exe: exe})
			}
			s.Focus.Agent = s.Focus.Chain[0]
			return s
		}
		cursor := in(1, "Cursor", "cursor-agent.exe", "Cursor.exe")
		antigravity := in(2, "Antigravity", "node.exe", "Antigravity.exe")
		claude := in(3, "Claude", "claude.exe", "Claude.exe")
		terminal := session(keyOf(4), alert.EventWaiting, time.Minute)
		terminal.Terminal = "VS Code"
		for _, tc := range []struct {
			s                      alert.Session
			where                  string
			windows, darwin, linux string // the hints
		}{
			{cursor, "Cursor", "(Cursor window)", "(Cursor window)", "(Cursor window)"},
			{antigravity, "Antigravity", "(Antigravity window)", "(Antigravity window)", "(Antigravity window)"},
			{claude, "Claude", "(app only)", "(app only)", "(can't bring forward)"},
			{terminal, "VS Code", "(VS Code window)", "(VS Code window)", "(VS Code window)"},
		} {
			for goos, hint := range map[string]string{"windows": tc.windows, "darwin": tc.darwin, "linux": tc.linux} {
				v := tray.BuildView([]alert.Session{tc.s}, alert.Mute{}, t0, goos)
				if len(v.Waiting) != 1 {
					t.Fatalf("%s on %s: %d waiting rows", tc.where, goos, len(v.Waiting))
				}
				if row, want := v.Waiting[0], "Claude Code \u00b7 api \u00b7 "+tc.where+" \u2014 waiting 1m"; row.Text != want || row.Hint != hint {
					t.Errorf("%s on %s: row %q with hint %q; want %q with %q", tc.where, goos, row.Text, row.Hint, want, hint)
				}
			}
		}
	})
}

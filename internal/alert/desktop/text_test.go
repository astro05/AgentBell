// SPDX-License-Identifier: MIT

package desktop_test

import (
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/alert/desktop"
)

func TestText(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-27 the title and body of each Event are the fixed ones", func(t *testing.T) {
		for _, tc := range []struct {
			kind                desktop.Kind
			name, message       string
			wantTitle, wantBody string
		}{
			{desktop.Done, "Claude Code", "", "Claude Code: finished", "The agent finished its turn."},
			{desktop.Waiting, "Claude Code", "Allow the edit?", "Claude Code: needs your input", "Allow the edit?"},
			{desktop.Waiting, "Claude Code", "", "Claude Code: needs your input", "The agent is waiting for your input or permission."},
			{desktop.Error, "Claude Code", "", "Claude Code: error", "The agent stopped with an error."},
			{desktop.Done, "my-agent", "", "my-agent: finished", "The agent finished its turn."},
			{desktop.Waiting, "my-agent", "", "my-agent: needs your input", "The agent is waiting for your input or permission."},
			{desktop.Error, "my-agent", "", "my-agent: error", "The agent stopped with an error."},
			{desktop.Done, "AgentBell", "", "AgentBell: finished", "The agent finished its turn."},
			{desktop.Waiting, "AgentBell", "Continue?", "AgentBell: needs your input", "Continue?"},
			{desktop.Error, "AgentBell", "", "AgentBell: error", "The agent stopped with an error."},
			// The test notification is AgentBell's own, whatever name comes with it.
			{desktop.Test, "Claude Code", "", "AgentBell: test", "If you can read this, desktop notifications work."},
			{desktop.Test, "", "ignored", "AgentBell: test", "If you can read this, desktop notifications work."},
		} {
			title, body := desktop.Text(tc.kind, tc.name, tc.message)
			if title != tc.wantTitle || body != tc.wantBody {
				t.Errorf("Text(%s, %q, %q) = %q, %q; want %q, %q", tc.kind, tc.name, tc.message, title, body, tc.wantTitle, tc.wantBody)
			}
		}
	})

	t.Run("SPEC-Alert-001-AC-28 the Agent's Message is one short line of plain text, and only waiting shows it", func(t *testing.T) {
		const waiting = "The agent is waiting for your input or permission."
		long := strings.Repeat("ab🔔 ", 1250) // 5,000 characters
		for _, tc := range []struct {
			name, message, want string
		}{
			{"line breaks, a tab and a direction mark", "Line1\nLine2\tx\u202Eevil 🔔", "Line1 Line2 xevil 🔔"},
			{"5,000 characters", long, string([]rune(long)[:120]) + "…"},
			{"exactly 120 characters", strings.Repeat("é", 120), strings.Repeat("é", 120)},
			{"121 characters", strings.Repeat("é", 121), strings.Repeat("é", 120) + "…"},
			{"runs of spaces and line breaks", "  a \r\n\r\n  b   c  ", "a b c"},
			{"other control characters", "a\x00b\x07c\x1b[31md\u0085e", "abc[31mde"},
			{"format characters", "a\u200Bb\u200Fc\uFEFFd", "abcd"},
			{"nothing left", " \n\t\u202E ", waiting},
			// The joiner holds a combined emoji together, and draws nothing itself.
			{"a combined emoji", "\U0001F469" + string(rune(0x200D)) + "\U0001F4BB is waiting", "\U0001F469" + string(rune(0x200D)) + "\U0001F4BB is waiting"},
			{"joiners and nothing else", " " + string(rune(0x200D)) + string(rune(0x200D)) + " ", waiting},
			{"bytes that are not UTF-8", "a\xffb", "a\uFFFDb"},
		} {
			if _, body := desktop.Text(desktop.Waiting, "Codex", tc.message); body != tc.want {
				t.Errorf("%s: the body is %q; want %q", tc.name, body, tc.want)
			}
		}
		for _, kind := range []desktop.Kind{desktop.Done, desktop.Error} {
			if _, body := desktop.Text(kind, "Codex", "Allow the edit?"); strings.Contains(body, "Allow") {
				t.Errorf("%s: the body is %q; want the Message ignored", kind, body)
			}
		}
	})
}

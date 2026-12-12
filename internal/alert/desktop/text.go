// SPDX-License-Identifier: MIT

// Package desktop shows Desktop notifications with each OS's own facility, and holds their
// fixed wording (SPEC-Alert-001 §2.1, §3.1).
package desktop

import (
	"strings"
	"unicode"
)

// Kind says what a Desktop notification is about: one of the Events, or the test of `agentbell test`.
type Kind string

// The kinds. The first three are the Events, by their names.
const (
	Done    Kind = "done"
	Waiting Kind = "waiting"
	Error   Kind = "error"
	Test    Kind = "test"
)

// Text returns the title and body of a Desktop notification (§3.1 "Text"). name is the Agent's
// display name. o is where the Alert came from: the title names it after the Agent. message is
// what the Agent said it is waiting for; only Waiting shows it.
func Text(kind Kind, name string, o Origin, message string) (title, body string) {
	origin := o.title()
	switch kind {
	case Waiting:
		body = oneLine(message)
		if body == "" {
			body = "The agent is waiting for your input or permission."
		}
		return name + origin + ": needs your input", body
	case Error:
		return name + origin + ": error", "The agent stopped with an error."
	case Test:
		return "AgentBell" + origin + ": test", "If you can read this, desktop notifications work."
	}
	return name + origin + ": finished", "The agent finished its turn."
}

// title is the Origin as a title shows it, after the Agent's name: " \u00b7 <project> in <terminal>",
// " \u00b7 <project>", or nothing without a project, even when the terminal is known. The project
// is made safe again here: it may come from outside, through _alert's command line.
func (o Origin) title() string {
	project := cut(clean(o.Project), maxProject)
	switch {
	case project == "":
		return ""
	case o.Terminal == "":
		return " \u00b7 " + project
	}
	return " \u00b7 " + project + " in " + o.Terminal
}

// maxMessage is how many characters of the Agent's Message a notification shows.
const maxMessage = 120

// joiner is the zero-width joiner, the one format character a Message keeps: it holds a combined
// emoji together, draws nothing itself, and can't change the order of the text around it.
const joiner = rune(0x200D)

// Message returns an Agent's Message as a notification shows it; "" when nothing of it is left.
// The foreground cuts it with this before it hands it on, so a long one never travels.
func Message(message string) string { return oneLine(message) }

// oneLine makes an Agent's Message safe and short enough to show: one line of plain text. The
// Message comes from the Agent's payload, which may carry anything, also characters that change
// how the text around them is drawn (U+202E turns it right to left).
func oneLine(message string) string { return cut(clean(message), maxMessage) }

// clean makes text from outside AgentBell (a Message, a folder's name) one line of plain text:
// CR, LF and TAB become spaces, other control and format characters go but the zero-width
// joiner, runs of spaces collapse. "" when nothing is left to read.
func clean(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r == '\r', r == '\n', r == '\t':
			b.WriteRune(' ')
		case r == joiner:
			b.WriteRune(r)
		case unicode.Is(unicode.Cc, r), unicode.Is(unicode.Cf, r):
		default:
			b.WriteRune(r)
		}
	}
	text := strings.Join(strings.Fields(b.String()), " ")
	if strings.Trim(text, string(joiner)+" ") == "" {
		return "" // nothing to read
	}
	return text
}

// cut shortens text to limit runes, marking a cut with "…".
func cut(text string, limit int) string {
	line := []rune(text)
	if len(line) > limit {
		return string(line[:limit]) + "…"
	}
	return text
}

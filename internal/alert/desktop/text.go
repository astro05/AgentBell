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
// display name. message is what the Agent said it is waiting for; only Waiting shows it.
func Text(kind Kind, name, message string) (title, body string) {
	switch kind {
	case Waiting:
		body = oneLine(message)
		if body == "" {
			body = "The agent is waiting for your input or permission."
		}
		return name + ": needs your input", body
	case Error:
		return name + ": error", "The agent stopped with an error."
	case Test:
		return "AgentBell: test", "If you can read this, desktop notifications work."
	}
	return name + ": finished", "The agent finished its turn."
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
func oneLine(message string) string {
	var b strings.Builder
	for _, r := range message {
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
	line := []rune(text)
	if len(line) > maxMessage {
		return string(line[:maxMessage]) + "…"
	}
	return string(line)
}

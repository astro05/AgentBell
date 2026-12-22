// SPDX-License-Identifier: MIT

package phone

import (
	"strings"
	"unicode"
)

// Kind is what a Phone alert is about: an Event's name, or the test.
type Kind string

// The kinds. The first three are the Events, by their names.
const (
	Done    Kind = "done"
	Waiting Kind = "waiting"
	Error   Kind = "error"
	Test    Kind = "test"
)

// ntfy's priorities: a high one makes the phone sound and vibrate at once.
const (
	priorityDefault = 3
	priorityHigh    = 4
)

// maxProject is how many characters of a project's name a Phone alert shows, as a Desktop
// notification does.
const maxProject = 40

// Message is the title, body and priority of a Phone alert (SPEC-Alert-002 D6): fixed wording
// around the Agent's display name and the project's name, and never what the Agent wrote, since
// the server can read it. project "" leaves the project out.
func Message(kind Kind, agent, project string) (title, body string, priority int) {
	who := clean(agent)
	if who == "" || kind == Test {
		who = "AgentBell"
	}
	if p := cut(clean(project), maxProject); p != "" && kind != Test {
		who += " · " + p
	}
	switch kind {
	case Waiting:
		return who + ": needs your input", "The agent is waiting for your input or permission.", priorityHigh
	case Error:
		return who + ": error", "The agent stopped with an error.", priorityHigh
	case Test:
		return who + ": test", "If you can read this, phone alerts work.", priorityDefault
	}
	return who + ": finished", "The agent finished its turn.", priorityDefault
}

// clean makes text from outside AgentBell (a folder's name) one line of plain text: line breaks
// and tabs become spaces, other control and format characters go, runs of spaces collapse.
func clean(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r == '\r', r == '\n', r == '\t':
			b.WriteRune(' ')
		case unicode.Is(unicode.Cc, r), unicode.Is(unicode.Cf, r):
		default:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// cut shortens text to limit characters, marking a cut with "…".
func cut(text string, limit int) string {
	line := []rune(text)
	if len(line) > limit {
		return string(line[:limit]) + "…"
	}
	return text
}

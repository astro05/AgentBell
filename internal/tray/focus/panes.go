// SPDX-License-Identifier: MIT

package focus

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// screen is what a console, or a Windows Terminal pane, shows: its size in cells and its visible
// lines without their trailing spaces.
type screen struct {
	cols, rows int
	lines      []string
}

// screenOfText reads a pane's visible text as UI Automation gives it: one row per line, each
// padded with spaces to the pane's width, each ended by CRLF.
func screenOfText(text string) screen {
	if text == "" {
		return screen{}
	}
	rows := strings.Split(strings.TrimSuffix(text, "\r\n"), "\r\n")
	s := screen{rows: len(rows), lines: make([]string, len(rows))}
	for i, r := range rows {
		s.cols = max(s.cols, utf8.RuneCountInString(r))
		s.lines[i] = strings.TrimRight(r, " ")
	}
	return s
}

// shows says whether a pane shows exactly the console's screen.
func (pane screen) shows(console screen) bool {
	return pane.cols == console.cols && pane.rows == console.rows && slices.Equal(pane.lines, console.lines)
}

// panesFor is the order in which Go to tries a tab's panes for the console (D21): first the
// panes that show exactly its screen, then the others of its size, then the rest. Windows
// Terminal sizes the console of each pane to the pane, so a pane of another size is the Agent's
// only when the console's screen couldn't be read (its size is then 0).
func panesFor(console screen, panes []screen) []int {
	var exact, sized, rest []int
	for i, p := range panes {
		switch {
		case console.cols == 0:
			rest = append(rest, i)
		case p.shows(console):
			exact = append(exact, i)
		case p.cols == console.cols && p.rows == console.rows:
			sized = append(sized, i)
		default:
			rest = append(rest, i)
		}
	}
	return slices.Concat(exact, sized, rest)
}

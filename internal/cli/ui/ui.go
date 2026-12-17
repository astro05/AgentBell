// SPDX-License-Identifier: MIT

// Package ui is the look of AgentBell's text output: marks, colours, headings and rounded-box
// tables that wrap to the terminal (SPEC-001 §3.1 "Output style", D14 to D16). It imports only the
// standard library, so every command may use it.
package ui

// Style is how text output looks: with or without colour, and how wide it may be (D15, D16).
type Style struct {
	Color bool // colour codes allowed
	Width int  // columns; 0: not a terminal, nothing wraps
}

// Mark is a state shown in front of a line or in a cell. Each has one meaning in every command.
type Mark int

const (
	MarkOK          Mark = iota // ✓ green: works, done, up to date
	MarkWarn                    // ! yellow: works, but needs the user (outdated, restart, partial)
	MarkProblem                 // ✗ red: doesn't work, or an installed Agent without a Hook
	MarkInfo                    // ℹ blue: information
	MarkNone                    // · dim: not there, nothing to do
	MarkNotPossible             // – dim: not possible (an Agent without hooks)
	MarkFix                     // → cyan: the command or action that fixes the line above
	MarkUpdate                  // ↑ cyan: a newer release exists
	MarkAsk                     // ? cyan: a question
)

// The SGR codes of the styles (§3.1 "Output style").
const (
	sgrBold   = "1"
	sgrDim    = "2"
	sgrRed    = "31"
	sgrGreen  = "32"
	sgrYellow = "33"
	sgrBlue   = "34"
	sgrCyan   = "36"
)

// marks holds each Mark's character and colour, in the order of the constants.
var marks = [...]struct{ char, sgr string }{
	MarkOK:          {"✓", sgrGreen},
	MarkWarn:        {"!", sgrYellow},
	MarkProblem:     {"✗", sgrRed},
	MarkInfo:        {"ℹ", sgrBlue},
	MarkNone:        {"·", sgrDim},
	MarkNotPossible: {"–", sgrDim},
	MarkFix:         {"→", sgrCyan},
	MarkUpdate:      {"↑", sgrCyan},
	MarkAsk:         {"?", sgrCyan},
}

// Mark is m's character, in its colour when s.Color.
func (s Style) Mark(m Mark) string { return s.Paint(m, marks[m].char) }

// Paint is text in m's colour (e.g. a picker's ticked box).
func (s Style) Paint(m Mark, text string) string { return s.sgr(marks[m].sgr, text) }

// Bold is text in bold.
func (s Style) Bold(text string) string { return s.sgr(sgrBold, text) }

// Dim is text dimmed.
func (s Style) Dim(text string) string { return s.sgr(sgrDim, text) }

// Heading is a section's title: bold.
func (s Style) Heading(text string) string { return s.Bold(text) }

// Error is the first line of an error: red.
func (s Style) Error(text string) string { return s.sgr(sgrRed, text) }

// sgr is text in the SGR code, closed by a reset; text alone without colour.
func (s Style) sgr(code, text string) string {
	if !s.Color {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

// Cells is the width of text on a terminal: one column per character (marks and box characters
// included), escape codes not counted.
func Cells(text string) int { return visible(split(text)) }

const escape = '\x1b'

// escapeLen is the length in bytes of the escape sequence text starts with, 0 when it starts with
// none. Only CSI sequences, which is all AgentBell writes, are known: ESC [, parameter bytes, then a
// final byte, 0x40 to 0x7E. A lone ESC, or one before any other byte, is one byte long. Text from
// files and other programs is made printable before it gets here (§3.1), so it holds no ESC.
func escapeLen(text string) int {
	if text == "" || text[0] != escape {
		return 0
	}
	if len(text) < 2 || text[1] != '[' {
		return 1
	}
	for i := 2; i < len(text); i++ {
		if text[i] >= 0x40 && text[i] <= 0x7e {
			return i + 1
		}
	}
	return len(text)
}

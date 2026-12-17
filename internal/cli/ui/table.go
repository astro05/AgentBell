// SPDX-License-Identifier: MIT

package ui

import (
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

// Table is a table with a rounded box: ╭─┬─╮, │, ├─┼─┤ under the head, ╰─┴─╯. A cell may hold
// several lines ("\n"); the row is as tall as its tallest cell. Columns are as wide as their widest
// line, plus one space each side; a table wider than s.Width wraps (D16).
type Table struct {
	Head []string
	Rows [][]string
}

// WriteTable writes t to w.
func (s Style) WriteTable(w io.Writer, t Table) error {
	widths := make([]int, len(t.Head))
	for _, row := range append([][]string{t.Head}, t.Rows...) {
		for i, cell := range row[:min(len(row), len(widths))] { // a cell past the head is left out
			for _, line := range strings.Split(cell, "\n") {
				widths[i] = max(widths[i], Cells(line))
			}
		}
	}
	head, rows := t.Head, t.Rows
	if col, narrower := s.narrow(widths); col >= 0 {
		widths[col] = narrower
		head = wrapColumn(head, col, narrower)
		rows = make([][]string, len(t.Rows))
		for i, cells := range t.Rows {
			rows[i] = wrapColumn(cells, col, narrower)
		}
	}
	var b strings.Builder
	b.WriteString(border(widths, "╭", "┬", "╮"))
	b.WriteString(row(widths, head))
	b.WriteString(border(widths, "├", "┼", "┤"))
	for _, cells := range rows {
		b.WriteString(row(widths, cells))
	}
	b.WriteString(border(widths, "╰", "┴", "╯"))
	_, err := io.WriteString(w, b.String())
	return err
}

// minColumn is the narrowest a column is made to fit the terminal (D16).
const minColumn = 12

// narrow says which column to narrow, and to what width, for a table of widths to fit s.Width
// (D16): the widest one, by as much as the table is too wide, but not below minColumn. col is -1
// when nothing is narrowed: not a terminal, a table that fits, or a widest column already at the
// minimum.
func (s Style) narrow(widths []int) (col, width int) {
	total := 1 // the left border
	col = -1
	for i, w := range widths {
		total += w + 3 // a space each side and the border after it
		if col < 0 || w > widths[col] {
			col = i
		}
	}
	if s.Width <= 0 || total <= s.Width || col < 0 {
		return -1, 0
	}
	width = max(widths[col]-(total-s.Width), minColumn)
	if width >= widths[col] {
		return -1, 0
	}
	return col, width
}

// wrapColumn is cells with the cell in column col wrapped to width.
func wrapColumn(cells []string, col, width int) []string {
	if col >= len(cells) {
		return cells
	}
	out := slices.Clone(cells)
	out[col] = wrap(out[col], width)
	return out
}

// Stream is a table drawn row by row; see StreamTable.
type Stream struct {
	w      io.Writer
	widths []int
	err    error // the first failed write: StreamTable has no error of its own to return it
}

// StreamTable draws a table whose rows arrive one by one (`test`): the column widths are given,
// each Row is written at once, and Close draws the bottom border. A longer cell wraps in its
// column. widths are the widths of the columns' text, without the space each side.
func (s Style) StreamTable(w io.Writer, head []string, widths []int) *Stream {
	t := &Stream{w: w, widths: widths}
	// A failed write is kept in t.err, and the next Row or Close returns it.
	_ = t.write(border(widths, "╭", "┬", "╮") + row(widths, t.wrapped(head)) + border(widths, "├", "┼", "┤"))
	return t
}

// Row writes one row.
func (t *Stream) Row(cells ...string) error { return t.write(row(t.widths, t.wrapped(cells))) }

// wrapped is cells, each wrapped to its column's width.
func (t *Stream) wrapped(cells []string) []string {
	out := make([]string, len(cells))
	for i, cell := range cells {
		if i < len(t.widths) {
			cell = wrap(cell, t.widths[i])
		}
		out[i] = cell
	}
	return out
}

// Close writes the bottom border.
func (t *Stream) Close() error { return t.write(border(t.widths, "╰", "┴", "╯")) }

func (t *Stream) write(text string) error {
	if t.err == nil {
		_, t.err = io.WriteString(t.w, text)
	}
	return t.err
}

// Wrap breaks each line of text that is wider than width with a table's rules (D16), for text
// outside a table that must fit the terminal too; the space a line breaks after is dropped. width
// below 1 (not a terminal) leaves text as it is.
func Wrap(text string, width int) string {
	if width < 1 {
		return text
	}
	lines := strings.Split(wrap(text, width), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return strings.Join(lines, "\n")
}

// wrap breaks each line of text that is wider than width (D16): after the last `\`, `/` or space
// that fits, else at width. Escape codes take no column and are never split; a colour still open at
// a break is closed there and opened again on the next line, so it stays inside the column.
func wrap(text string, width int) string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		units := split(line)
		for visible(units) > width {
			fits := max(upTo(units, width), 1) // at least one character a line, so this ends
			at := fits
			for i := fits - 1; i > 0; i-- {
				if u := units[i]; u == `\` || u == "/" || u == " " {
					at = i + 1
					break
				}
			}
			line, open := strings.Join(units[:at], ""), openSGR(units[:at])
			units = units[at:]
			if open != "" {
				line += reset
				units = append([]string{open}, units...)
			}
			out = append(out, line)
		}
		out = append(out, strings.Join(units, ""))
	}
	return strings.Join(out, "\n")
}

// reset ends every SGR style.
const reset = "\x1b[0m"

// openSGR is the SGR code still in effect at the end of units: the last one, unless a reset came
// after it; "" when none is.
func openSGR(units []string) string {
	open := ""
	for _, u := range units {
		switch {
		case u == reset || u == "\x1b[m":
			open = ""
		case isEscape(u) && strings.HasSuffix(u, "m"):
			open = u
		}
	}
	return open
}

// split cuts line into units: one character, or one whole escape sequence.
func split(line string) []string {
	var units []string
	for i := 0; i < len(line); {
		n := escapeLen(line[i:])
		if n == 0 {
			_, n = utf8.DecodeRuneInString(line[i:])
		}
		units = append(units, line[i:i+n])
		i += n
	}
	return units
}

// upTo is how many units hold the first width visible characters.
func upTo(units []string, width int) int {
	cells := 0
	for i, u := range units {
		if !isEscape(u) {
			if cells == width {
				return i
			}
			cells++
		}
	}
	return len(units)
}

func visible(units []string) int {
	n := 0
	for _, u := range units {
		if !isEscape(u) {
			n++
		}
	}
	return n
}

func isEscape(unit string) bool { return unit[0] == escape }

// border is a horizontal line of the box, with left, cross and right at its corners and joints.
func border(widths []int, left, cross, right string) string {
	parts := make([]string, len(widths))
	for i, width := range widths {
		parts[i] = strings.Repeat("─", width+2)
	}
	return left + strings.Join(parts, cross) + right + "\n"
}

// row is cells drawn in columns of widths: as many lines as its tallest cell has, each cell's
// lines padded to its column's width.
func row(widths []int, cells []string) string {
	lines := make([][]string, len(widths))
	height := 1
	for i := range widths {
		if i < len(cells) {
			lines[i] = strings.Split(cells[i], "\n")
		}
		height = max(height, len(lines[i]))
	}
	var b strings.Builder
	for n := range height {
		b.WriteString("│")
		for i, width := range widths {
			line := ""
			if n < len(lines[i]) {
				line = lines[i][n]
			}
			b.WriteString(" " + line + strings.Repeat(" ", max(width-Cells(line), 0)) + " │")
		}
		b.WriteString("\n")
	}
	return b.String()
}

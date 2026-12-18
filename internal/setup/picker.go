// SPDX-License-Identifier: MIT

package setup

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/cli/ui"
)

// PickItem is one Agent in the picker.
type PickItem struct {
	ID, Name string
	About    string // shown after the name, e.g. "detected, hook installed"
	// Unsupported is why the Agent can't be picked, shown as "not supported: <reason>"; "" when
	// it can.
	Unsupported string
	Ticked      bool // ticked when the picker opens
}

// PickMode is how the picker reads the person's choice.
type PickMode int

// The modes of the picker (D9).
const (
	PickKeys  PickMode = iota // key by key, in a terminal in raw mode
	PickLines                 // a numbered list, answered line by line (SPEC-001 TerminalLine)
)

// Picker asks a person which Agents to take (D9).
type Picker struct {
	Title string
	Mode  PickMode
	Width int      // of the terminal, in columns; 0 when unknown. No line of the picker is as long.
	Style ui.Style // of the stream the picker draws on: colour or none (§3.2 "Picker")
}

// Pick shows items on out and reads the person's choice from in. It returns the IDs of the
// ticked items, in their order. Cancelling (Esc, q, Ctrl+C read as a key, or input that ends)
// returns cli.ErrInterrupted; the end of ctx returns its error. Either way nothing is picked.
// With no items there is nothing to pick, and nothing is shown.
func (p Picker) Pick(ctx context.Context, in io.Reader, out io.Writer, items []PickItem) ([]string, error) {
	if len(items) == 0 {
		return []string{}, nil
	}
	ticked := make([]bool, len(items))
	for i, it := range items {
		ticked[i] = it.Ticked && it.Unsupported == ""
	}
	var err error
	if p.Mode == PickKeys {
		err = p.keys(ctx, in, out, items, ticked)
	} else {
		err = p.lines(ctx, in, out, items, ticked)
	}
	if err != nil {
		return nil, err
	}
	picked := []string{}
	for i, it := range items {
		if ticked[i] {
			picked = append(picked, it.ID)
		}
	}
	return picked, nil
}

// The keys the raw-mode picker knows.
type key int

const (
	keyNone key = iota // a key that means nothing here
	keyMore            // the start of an escape sequence whose end hasn't come yet
	keyUp
	keyDown
	keyTick
	keyAll
	keyEnter
	keyCancel
)

// How long a lone Esc waits for the rest of an escape sequence (an arrow key sent in two parts,
// over a slow connection) before it counts as Esc. A sequence that has begun waits for its end.
const escWait = 30 * time.Millisecond

// keys runs the raw-mode picker: one frame drawn first, and drawn again after every key.
func (p Picker) keys(ctx context.Context, in io.Reader, out io.Writer, items []PickItem, ticked []bool) error {
	done := make(chan struct{})
	defer close(done)
	chunks := pump(in, done)

	cursor, drawn := 0, 0
	draw := func() {
		var b strings.Builder
		if drawn > 0 {
			fmt.Fprintf(&b, "\x1b[%dA", drawn) // back to the first line of the last frame
		}
		lines := p.frame(items, ticked, cursor)
		for _, line := range lines {
			b.WriteString("\r\x1b[2K" + line + "\r\n")
		}
		drawn = len(lines)
		_, _ = io.WriteString(out, b.String())
	}
	_, _ = io.WriteString(out, "\x1b[?25l") // no blinking cursor over the list
	defer func() { _, _ = io.WriteString(out, "\x1b[?25h") }()
	draw()

	var buf []byte
	for {
		if len(buf) == 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case chunk, ok := <-chunks:
				if !ok {
					return cli.ErrInterrupted // the input ended: nobody is there to pick
				}
				buf = chunk
			}
		}
		k, n := readKey(buf)
		if k == keyMore {
			var wait <-chan time.Time // nil: no end to the wait
			if len(buf) == 1 {
				wait = time.After(escWait)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case chunk, ok := <-chunks:
				if ok {
					buf = append(buf, chunk...)
					continue
				}
				k, n = keyCancel, len(buf) // Esc, and then the input ended
			case <-wait:
				k, n = keyCancel, 1 // Esc on its own
			}
		}
		buf = buf[n:]
		switch k {
		case keyUp:
			cursor = max(cursor-1, 0)
		case keyDown:
			cursor = min(cursor+1, len(items)-1)
		case keyTick:
			if items[cursor].Unsupported == "" {
				ticked[cursor] = !ticked[cursor]
			}
		case keyAll:
			for i, it := range items {
				ticked[i] = it.Unsupported == ""
			}
		}
		draw()
		switch k {
		case keyEnter:
			return nil
		case keyCancel:
			return cli.ErrInterrupted
		}
	}
}

// readKey reads the first key of b and returns it with the number of bytes it takes.
func readKey(b []byte) (key, int) {
	switch c := b[0]; c {
	case 0x1b:
		if len(b) == 1 {
			return keyMore, 1
		}
		switch b[1] {
		case 'O': // SS3: one more byte
			if len(b) < 3 {
				return keyMore, len(b)
			}
			return arrow(b[2]), 3
		case '[': // CSI: parameters, then a final byte
			for i := 2; i < len(b); i++ {
				if b[i] >= 0x40 && b[i] <= 0x7e {
					if i == 2 {
						return arrow(b[i]), 3
					}
					return keyNone, i + 1 // a key with modifiers (Ctrl+arrow, …): nothing here
				}
			}
			return keyMore, len(b)
		}
		return keyCancel, 1 // Esc, and then another key
	case 0x03, 'q', 'Q':
		return keyCancel, 1
	case '\r', '\n':
		return keyEnter, 1
	case ' ':
		return keyTick, 1
	case 'a', 'A':
		return keyAll, 1
	case 'k':
		return keyUp, 1
	case 'j':
		return keyDown, 1
	}
	_, n := utf8.DecodeRune(b)
	return keyNone, n
}

func arrow(final byte) key {
	switch final {
	case 'A':
		return keyUp
	case 'B':
		return keyDown
	}
	return keyNone
}

// pump reads in, chunk by chunk, until it ends or done is closed. Once the picker is done its
// goroutine may still wait in a Read, and takes what is typed next: nothing may read in after the
// raw-mode picker.
func pump(in io.Reader, done <-chan struct{}) <-chan []byte {
	chunks := make(chan []byte)
	go func() {
		defer close(chunks)
		buf := make([]byte, 64)
		for {
			n, err := in.Read(buf)
			if n > 0 {
				select {
				case chunks <- bytes.Clone(buf[:n]):
				case <-done:
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	return chunks
}

// pickHelp is the raw-mode picker's help line.
const pickHelp = "↑↓ or j/k move · Space ticks · a ticks all · Enter goes on · q cancels"

// frame is what the raw-mode picker shows (§3.2 "Picker"): its title in bold and its help dimmed,
// a blank line, then one line per item, the cursor on one of them.
func (p Picker) frame(items []PickItem, ticked []bool, cursor int) []string {
	st := p.Style
	lines := []string{st.Bold(p.fit(p.Title)), st.Dim(p.fit(pickHelp)), ""}
	for i, it := range items {
		lead := "  "
		if i == cursor {
			lead = st.Paint(ui.MarkFix, "❯") + " "
		}
		lines = append(lines, lead+p.row(items, it, ticked[i], i == cursor, 2))
	}
	return lines
}

// row is an item as both pickers show it: its box (◉ ticked, ◯ not, – when it can't be
// ticked), its name padded to the longest, and what is known of it, dimmed; the name is bold
// under the cursor. used is how many columns come before it on its line.
func (p Picker) row(items []PickItem, it PickItem, ticked, current bool, used int) string {
	width := 0
	for _, other := range items {
		width = max(width, ui.Cells(other.Name))
	}
	box, boxMark, about := "◯", ui.MarkNone, it.About
	switch {
	case it.Unsupported != "":
		box, boxMark, about = "–", ui.MarkNotPossible, "not supported: "+it.Unsupported
	case ticked:
		box, boxMark = "◉", ui.MarkOK
	}
	name, gap := it.Name+strings.Repeat(" ", width-ui.Cells(it.Name)), "  "
	if about == "" {
		name, gap = it.Name, "" // no spaces at the end of the line
	}
	parts := p.cut([]string{box, " ", name, gap, about}, used)
	// A part is styled only when something of it shows: no codes around nothing.
	st := p.Style
	if parts[0] != "" && parts[0] != "◯" { // an unticked box keeps the text's own colour
		parts[0] = st.Paint(boxMark, parts[0])
	}
	if current && parts[2] != "" {
		parts[2] = st.Bold(parts[2])
	}
	if parts[4] != "" {
		parts[4] = st.Dim(parts[4])
	}
	return strings.Join(parts, "")
}

// fit cuts line to the width of the terminal: a line that wraps would break the redrawing.
// Characters are counted as one column each, which the names and reasons of the catalogue are.
func (p Picker) fit(line string) string {
	return p.cut([]string{line}, 0)[0]
}

// cut shortens the parts of one line, used columns in, so that the line stays narrower than the
// terminal: the parts past the width are emptied, and the last one kept ends in "…". An empty
// part stays empty, and a styled part can be styled after.
func (p Picker) cut(parts []string, used int) []string {
	total := used
	for _, part := range parts {
		total += ui.Cells(part)
	}
	if p.Width <= 1 || total < p.Width {
		return parts
	}
	room := p.Width - 2 - used // the line ends one column short of the width, "…" included
	out := make([]string, len(parts))
	if room < 0 {
		return out // no room even for "…": nothing of the parts shows
	}
	for i, part := range parts {
		runes := []rune(part)
		if len(runes) > room {
			out[i] = string(runes[:room]) + "…"
			break
		}
		out[i], room = part, room-len(runes)
	}
	return out
}

// lines runs the line-mode picker.
func (p Picker) lines(ctx context.Context, in io.Reader, out io.Writer, items []PickItem, ticked []bool) error {
	show := func() {
		fmt.Fprintln(out, p.Title+":")
		for i, it := range items {
			fmt.Fprintf(out, "%3d %s\n", i+1, p.row(items, it, ticked[i], false, 4))
		}
	}
	show()
	for {
		fmt.Fprint(out, "Numbers to tick or untick (e.g. 1 3), all, none, q to cancel; Enter goes on: ")
		line, ended, err := readLineCtx(ctx, in)
		if err != nil {
			return err
		}
		words := strings.Fields(strings.ToLower(line))
		switch {
		case len(words) == 0 && ended:
			return cli.ErrInterrupted // the input ended: nobody is there to pick
		case len(words) == 0:
			return nil
		case len(words) == 1 && words[0] == "q":
			return cli.ErrInterrupted
		case len(words) == 1 && words[0] == "all":
			for i, it := range items {
				ticked[i] = it.Unsupported == ""
			}
			show()
			continue
		case len(words) == 1 && words[0] == "none":
			clear(ticked)
			show()
			continue
		}
		if toggle(out, items, ticked, words) {
			show()
		}
		if ended {
			return cli.ErrInterrupted
		}
	}
}

// toggle ticks or unticks the items words number, all or none of them: a word that names no
// item that can be picked is said, and nothing changes.
func toggle(out io.Writer, items []PickItem, ticked []bool, words []string) bool {
	var picked []int
	for _, w := range words {
		n, err := strconv.Atoi(w)
		switch {
		case err != nil || n < 1 || n > len(items):
			fmt.Fprintf(out, "%s isn't on the list.\n", w)
			return false
		case items[n-1].Unsupported != "":
			fmt.Fprintf(out, "%d can't be picked: %s is not supported.\n", n, items[n-1].Name)
			return false
		}
		picked = append(picked, n-1)
	}
	for _, i := range picked {
		ticked[i] = !ticked[i]
	}
	return true
}

// readLineCtx reads one line from in, a byte at a time so that nothing after it is taken. ended
// is true when in ended on it. The end of ctx (Ctrl+C) returns its error at once, and leaves the
// reading goroutine behind: the command ends then.
func readLineCtx(ctx context.Context, in io.Reader) (line string, ended bool, err error) {
	type result struct {
		line  string
		ended bool
	}
	got := make(chan result, 1)
	go func() {
		var b []byte
		one := make([]byte, 1)
		for {
			n, err := in.Read(one)
			if n == 1 && one[0] == '\n' {
				got <- result{string(b), false}
				return
			}
			if n == 1 {
				b = append(b, one[0])
			}
			if err != nil {
				got <- result{string(b), true}
				return
			}
		}
	}()
	select {
	case <-ctx.Done():
		return "", false, ctx.Err()
	case r := <-got:
		return r.line, r.ended, nil
	}
}

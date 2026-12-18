// SPDX-License-Identifier: MIT

package focus

import (
	"slices"
	"strings"
	"testing"
)

func TestPanesFor(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-43 the panes that show the Agent's console are tried first, then those of its size", func(t *testing.T) {
		// A pane's text as UI Automation gives it: rows padded to the pane's width, each ended by CRLF.
		pane := func(cols int, rows ...string) screen {
			var b strings.Builder
			for _, r := range rows {
				b.WriteString(r + strings.Repeat(" ", cols-len([]rune(r))) + "\r\n")
			}
			return screenOfText(b.String())
		}
		if got := pane(6, "C:\\>", "", "é"); got.cols != 6 || got.rows != 3 || !slices.Equal(got.lines, []string{"C:\\>", "", "é"}) {
			t.Fatalf("read %+v", got)
		}
		if got := screenOfText(""); got.cols != 0 || got.rows != 0 {
			t.Fatalf("no text read as %+v", got)
		}
		console := screen{cols: 6, rows: 2, lines: []string{"claude", "> fix"}}
		panes := []screen{
			pane(6, "C:\\>", ""),            // 0: its size, another text
			pane(9, "claude", "> fix"),      // 1: its text, another size
			pane(6, "claude", "> fix"),      // 2: it
			pane(6, "claude", "> fix", "x"), // 3: another height
			pane(6, "claude", "> fix"),      // 4: the same as it
		}
		if got, want := panesFor(console, panes), []int{2, 4, 0, 1, 3}; !slices.Equal(got, want) {
			t.Errorf("order %v; want %v", got, want)
		}
		// A console that couldn't be read: every pane, in the tree's order.
		if got, want := panesFor(screen{}, panes), []int{0, 1, 2, 3, 4}; !slices.Equal(got, want) {
			t.Errorf("order without the console %v; want %v", got, want)
		}
		if panes[2].shows(screen{}) || !panes[2].shows(console) {
			t.Error("shows")
		}
	})
}

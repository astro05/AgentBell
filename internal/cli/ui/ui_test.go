// SPDX-License-Identifier: MIT

package ui_test

import (
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/cli/ui"
)

func TestStyle(t *testing.T) {
	t.Run("SPEC-001-AC-47 marks and text styles are plain without colour and in their SGR code with it", func(t *testing.T) {
		plain, color := ui.Style{Color: false}, ui.Style{Color: true}
		for _, c := range []struct {
			mark       ui.Mark
			char, code string
		}{
			{ui.MarkOK, "✓", "\x1b[32m"},
			{ui.MarkWarn, "!", "\x1b[33m"},
			{ui.MarkProblem, "✗", "\x1b[31m"},
			{ui.MarkInfo, "ℹ", "\x1b[34m"},
			{ui.MarkNone, "·", "\x1b[2m"},
			{ui.MarkNotPossible, "–", "\x1b[2m"},
			{ui.MarkFix, "→", "\x1b[36m"},
			{ui.MarkUpdate, "↑", "\x1b[36m"},
			{ui.MarkAsk, "?", "\x1b[36m"},
		} {
			if got := plain.Mark(c.mark); got != c.char {
				t.Errorf("without colour, Mark(%d) = %q, want %q", c.mark, got, c.char)
			}
			if got, want := color.Mark(c.mark), c.code+c.char+"\x1b[0m"; got != want {
				t.Errorf("with colour, Mark(%d) = %q, want %q", c.mark, got, want)
			}
			if got, want := color.Paint(c.mark, "[x]"), c.code+"[x]\x1b[0m"; got != want {
				t.Errorf("with colour, Paint(%d) = %q, want %q", c.mark, got, want)
			}
			if got := plain.Paint(c.mark, "[x]"); got != "[x]" {
				t.Errorf("without colour, Paint(%d) = %q, want %q", c.mark, got, "[x]")
			}
		}
		for _, c := range []struct {
			name  string
			draw  func(ui.Style, string) string
			color string
		}{
			{"Bold", ui.Style.Bold, "\x1b[1mtext\x1b[0m"},
			{"Dim", ui.Style.Dim, "\x1b[2mtext\x1b[0m"},
			{"Heading", ui.Style.Heading, "\x1b[1mtext\x1b[0m"},
			{"Error", ui.Style.Error, "\x1b[31mtext\x1b[0m"},
		} {
			if got := c.draw(plain, "text"); got != "text" {
				t.Errorf("without colour, %s = %q, want %q", c.name, got, "text")
			}
			if got := c.draw(color, "text"); got != c.color {
				t.Errorf("with colour, %s = %q, want %q", c.name, got, c.color)
			}
		}
	})
}

func TestWriteTable(t *testing.T) {
	t.Run("SPEC-001-AC-48 a rounded box, columns as wide as their widest line, a cell on two lines", func(t *testing.T) {
		table := ui.Table{
			Head: []string{"Agent", "Hook"},
			Rows: [][]string{
				{"Claude Code", "✓ installed"},
				{"Grok Build", "a.json\nb.json"},
			},
		}
		var out strings.Builder
		if err := (ui.Style{Width: 0}).WriteTable(&out, table); err != nil {
			t.Fatal(err)
		}
		want := "" +
			"╭─────────────┬─────────────╮\n" +
			"│ Agent       │ Hook        │\n" +
			"├─────────────┼─────────────┤\n" +
			"│ Claude Code │ ✓ installed │\n" +
			"│ Grok Build  │ a.json      │\n" +
			"│             │ b.json      │\n" +
			"╰─────────────┴─────────────╯\n"
		if out.String() != want {
			t.Errorf("WriteTable wrote\n%s\nwant\n%s", out.String(), want)
		}
	})
}

func TestWriteTableExtraCells(t *testing.T) {
	// The head says how many columns there are: a cell past them is left out, as StreamTable does.
	var out strings.Builder
	table := ui.Table{Head: []string{"Agent"}, Rows: [][]string{{"Kiro", "extra"}}}
	if err := (ui.Style{}).WriteTable(&out, table); err != nil {
		t.Fatal(err)
	}
	want := "" +
		"╭───────╮\n" +
		"│ Agent │\n" +
		"├───────┤\n" +
		"│ Kiro  │\n" +
		"╰───────╯\n"
	if out.String() != want {
		t.Errorf("WriteTable wrote\n%s\nwant\n%s", out.String(), want)
	}
}

func TestWriteTableWraps(t *testing.T) {
	t.Run("SPEC-001-AC-49 a table wider than the terminal narrows its widest column and wraps it there", func(t *testing.T) {
		path := `C:\Users\Example User\AppData\Roaming\devin\config.json`
		table := ui.Table{
			Head: []string{"Agent", "Installed", "Hook", "Settings file"},
			Rows: [][]string{{"GitHub Copilot CLI", "✓ yes", "✗ absent", path}},
		}
		draw := func(width int, t2 ui.Table) string {
			var out strings.Builder
			if err := (ui.Style{Width: width}).WriteTable(&out, t2); err != nil {
				t.Fatal(err)
			}
			return out.String()
		}

		// 103 columns wide: the path's column loses 23 and breaks after the last `\` that fits.
		want := "" +
			"╭────────────────────┬───────────┬──────────┬──────────────────────────────────╮\n" +
			"│ Agent              │ Installed │ Hook     │ Settings file                    │\n" +
			"├────────────────────┼───────────┼──────────┼──────────────────────────────────┤\n" +
			`│ GitHub Copilot CLI │ ✓ yes     │ ✗ absent │ C:\Users\Example User\AppData\   │` + "\n" +
			`│                    │           │          │ Roaming\devin\config.json        │` + "\n" +
			"╰────────────────────┴───────────┴──────────┴──────────────────────────────────╯\n"
		got := draw(80, table)
		if got != want {
			t.Errorf("at 80 columns WriteTable wrote\n%s\nwant\n%s", got, want)
		}
		for _, line := range strings.Split(strings.TrimSuffix(got, "\n"), "\n") {
			if ui.Cells(line) > 80 {
				t.Errorf("line of %d columns at width 80: %q", ui.Cells(line), line)
			}
		}

		// Not a terminal: nothing wraps.
		if got := draw(0, table); !strings.Contains(got, "│ "+path+" │") {
			t.Errorf("at width 0 the path should be whole on one line:\n%s", got)
		}

		// A word longer than the column breaks at the column's width.
		long := strings.Repeat("a", 90)
		got = draw(80, ui.Table{Head: []string{"Name", "Value"}, Rows: [][]string{{"word", long}}})
		if !strings.Contains(got, "│ word │ "+strings.Repeat("a", 69)+" │\n│      │ "+strings.Repeat("a", 21)+strings.Repeat(" ", 48)+" │\n") {
			t.Errorf("a 90-letter word in a 69-column cell should break after 69 letters:\n%s", got)
		}

		// The column is never narrower than 12, even when the table stays wider than the terminal.
		got = draw(80, ui.Table{Head: []string{"Name", "Value"}, Rows: [][]string{{strings.Repeat("n", 70), strings.Repeat("v", 72)}}})
		if !strings.Contains(got, "│ "+strings.Repeat("n", 70)+" │ "+strings.Repeat("v", 12)+" │\n") {
			t.Errorf("the widest column should stop narrowing at 12 columns:\n%s", got)
		}
	})
}

func TestStreamTable(t *testing.T) {
	t.Run("SPEC-001-AC-50 a streamed table writes each row as it comes and wraps a long cell in its column", func(t *testing.T) {
		var out strings.Builder
		written := func(want string) {
			t.Helper()
			if out.String() != want {
				t.Fatalf("written so far:\n%s\nwant:\n%s", out.String(), want)
			}
			out.Reset()
		}
		stream := (ui.Style{}).StreamTable(&out, []string{"Step", "Result", "With"}, []int{20, 10, 9})
		written("" +
			"╭──────────────────────┬────────────┬───────────╮\n" +
			"│ Step                 │ Result     │ With      │\n" +
			"├──────────────────────┼────────────┼───────────┤\n")
		if err := stream.Row("Sound chime", "✓ played", "PlaySound"); err != nil {
			t.Fatal(err)
		}
		written("│ Sound chime          │ ✓ played   │ PlaySound │\n")
		if err := stream.Row(`Sound C:\Sounds\long-name.wav`, "✓ played", "PlaySound"); err != nil {
			t.Fatal(err)
		}
		written("" +
			`│ Sound C:\Sounds\     │ ✓ played   │ PlaySound │` + "\n" +
			"│ long-name.wav        │            │           │\n")
		if err := stream.Close(); err != nil {
			t.Fatal(err)
		}
		written("╰──────────────────────┴────────────┴───────────╯\n")
	})
}

func TestStreamTableEdges(t *testing.T) {
	t.Run("SPEC-001-AC-50 a coloured cell that wraps keeps its colour inside its column", func(t *testing.T) {
		var out strings.Builder
		stream := (ui.Style{Color: true}).StreamTable(&out, []string{"Step", "Result"}, []int{5, 9})
		out.Reset()
		if err := stream.Row("chime", "\x1b[32m✓ played ok\x1b[0m"); err != nil {
			t.Fatal(err)
		}
		want := "" +
			"│ chime │ \x1b[32m✓ played \x1b[0m │\n" +
			"│       │ \x1b[32mok\x1b[0m        │\n"
		if out.String() != want {
			t.Errorf("Row wrote\n%q\nwant\n%q", out.String(), want)
		}
	})
	t.Run("a head wider than its column wraps instead of failing", func(t *testing.T) {
		var out strings.Builder
		stream := (ui.Style{}).StreamTable(&out, []string{"Desktop notification"}, []int{8})
		if err := stream.Close(); err != nil {
			t.Fatal(err)
		}
		want := "" +
			"╭──────────╮\n" +
			"│ Desktop  │\n" +
			"│ notifica │\n" +
			"│ tion     │\n" +
			"├──────────┤\n" +
			"╰──────────╯\n"
		if out.String() != want {
			t.Errorf("StreamTable wrote\n%s\nwant\n%s", out.String(), want)
		}
	})
}

func TestCells(t *testing.T) {
	t.Run("SPEC-001-AC-51 marks and box characters take one column each, escape codes none", func(t *testing.T) {
		for _, c := range []struct {
			text string
			want int
		}{
			{"✓ installed", 11},
			{"╭──╮", 4},
			{"José", 4},
			{"\x1b[32m✓\x1b[0m ok", 4},
		} {
			if got := ui.Cells(c.text); got != c.want {
				t.Errorf("Cells(%q) = %d, want %d", c.text, got, c.want)
			}
		}
	})
}

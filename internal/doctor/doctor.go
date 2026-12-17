// SPDX-License-Identifier: MIT

// Package doctor builds the `agentbell doctor` report: sections of items, each checked within its
// own time, shown as text or as one JSON document (SPEC-001 §3.1 "Doctor"). Feature modules
// implement Section; this package imports none of them (D6).
package doctor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/astro05/AgentBell/internal/cli/ui"
)

// ItemStatus says how an Item stands.
type ItemStatus string

// The statuses of an Item. Only StatusProblem counts as a problem.
const (
	StatusOK      ItemStatus = "ok"
	StatusInfo    ItemStatus = "info"
	StatusWarn    ItemStatus = "warn"
	StatusProblem ItemStatus = "problem"
)

// Section is one part of the report, such as Configuration or Alert.
type Section interface {
	Title() string
	Check(ctx context.Context) []Item // must honour ctx; doctor gives each section 2 s
}

// Item is one line of a section.
type Item struct {
	Label  string     `json:"label"`
	Value  string     `json:"value"`
	Status ItemStatus `json:"status"`
	Hint   string     `json:"hint"` // optional: what the user can do
}

// SectionTime is how long one section may take (EC-18).
const SectionTime = 2 * time.Second

// Timeout is the Value of the one item a section that took too long shows.
const Timeout = "did not finish within 2 s"

// Func returns a Section titled title whose Check is check.
func Func(title string, check func(ctx context.Context) []Item) Section {
	return funcSection{title: title, check: check}
}

type funcSection struct {
	title string
	check func(ctx context.Context) []Item
}

func (s funcSection) Title() string                    { return s.title }
func (s funcSection) Check(ctx context.Context) []Item { return s.check(ctx) }

// report is the `doctor --json` document; the field order is the contract (§3.1).
type report struct {
	SchemaVersion int             `json:"schemaVersion"`
	Sections      []reportSection `json:"sections"`
	Problems      int             `json:"problems"`
}

type reportSection struct {
	Title string `json:"title"`
	Items []Item `json:"items"`
}

// Run checks every section in order (each with its own 2 s deadline), writes the report as text
// or as one JSON document to w, and returns the number of "problem" items. Text comes section by
// section, as each is checked, in style (§3.1 "Doctor text report"). When ctx ends, Run stops
// after the section it is checking.
func Run(ctx context.Context, sections []Section, w io.Writer, asJSON bool, style ui.Style) (problems int) {
	doc := report{SchemaVersion: 1, Sections: []reportSection{}}
	warnings := 0
	// A failed write means the reader went away (`| head -1`): not an error (SPEC-001 EC-17).
	for i, s := range sections {
		items := check(ctx, s)
		if ctx.Err() != nil {
			return problems // Ctrl+C: the caller exits 130
		}
		for _, it := range items {
			switch it.Status {
			case StatusProblem:
				problems++
			case StatusWarn:
				warnings++
			}
		}
		doc.Sections = append(doc.Sections, reportSection{Title: s.Title(), Items: items})
		if !asJSON {
			if i > 0 {
				_, _ = io.WriteString(w, "\n")
			}
			_, _ = io.WriteString(w, text(style, s.Title(), items))
		}
	}
	doc.Problems = problems
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false) // paths keep their own characters: nothing is HTML here
		_ = enc.Encode(doc)
		return problems
	}
	_, _ = io.WriteString(w, "\n"+summary(style, problems, warnings)+"\n")
	return problems
}

// check runs one section's Check within SectionTime. A section that doesn't return in time is
// left behind: it shows one problem item, and the report goes on.
func check(ctx context.Context, s Section) []Item {
	ctx, cancel := context.WithTimeout(ctx, SectionTime)
	defer cancel()
	done := make(chan []Item, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- []Item{{Label: "Check", Value: fmt.Sprintf("failed: %v", r), Status: StatusProblem}}
			}
		}()
		done <- s.Check(ctx)
	}()
	select {
	case items := <-done:
		if items == nil {
			items = []Item{}
		}
		return items
	case <-ctx.Done():
		return []Item{{Label: "Check", Value: Timeout, Status: StatusProblem}}
	}
}

// The mark of each status in the text report; a status it doesn't know shows as info.
var marks = map[ItemStatus]ui.Mark{
	StatusOK:      ui.MarkOK,
	StatusInfo:    ui.MarkInfo,
	StatusWarn:    ui.MarkWarn,
	StatusProblem: ui.MarkProblem,
}

// text is one section as the text report shows it: its title in bold, then one line per item with
// its mark, the label padded to the section's longest and the value; the hint goes on a line of
// its own, after "→". A value of several lines (the log's last lines) goes on, indented, below its
// first, and so does the hint.
func text(style ui.Style, title string, items []Item) string {
	var b strings.Builder
	b.WriteString(style.Heading(printable(title)) + "\n")
	width := 0
	for _, it := range items {
		width = max(width, ui.Cells(printable(it.Label)))
	}
	indent := strings.Repeat(" ", 2+1+1+width+2) // "  ✓ " + label + "  "
	for _, it := range items {
		mark, known := marks[it.Status]
		if !known {
			mark = ui.MarkInfo
		}
		label := printable(it.Label)
		lines := strings.Split(strings.TrimRight(it.Value, "\n"), "\n")
		line := fmt.Sprintf("  %s %s%s  %s", style.Mark(mark), label, strings.Repeat(" ", width-ui.Cells(label)), printable(lines[0]))
		b.WriteString(strings.TrimRight(line, " ") + "\n") // an empty value leaves no padding behind
		for _, line := range lines[1:] {
			b.WriteString(indent + printable(line) + "\n")
		}
		if it.Hint != "" {
			b.WriteString(indent + style.Mark(ui.MarkFix) + " " + printable(it.Hint) + "\n")
		}
	}
	return b.String()
}

// summary is the report's last line: no problems, or how many problems and warnings were found.
func summary(style ui.Style, problems, warnings int) string {
	var counts []string
	if problems > 0 {
		counts = append(counts, plural(problems, "problem"))
	}
	if warnings > 0 {
		counts = append(counts, plural(warnings, "warning"))
	}
	switch {
	case problems > 0:
		return style.Mark(ui.MarkProblem) + " " + strings.Join(counts, " and ") + " found."
	case warnings > 0:
		return style.Mark(ui.MarkWarn) + " " + strings.Join(counts, " and ") + " found."
	default:
		return style.Mark(ui.MarkOK) + " No problems found."
	}
}

// plural is "1 problem" or "2 problems".
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// printable is s as it may be shown on a terminal: values come from files and other programs,
// and a control character in them (an escape sequence) must not reach the screen.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return unicode.ReplacementChar
		}
		return r
	}, s)
}

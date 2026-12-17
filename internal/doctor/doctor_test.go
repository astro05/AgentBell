// SPDX-License-Identifier: MIT

package doctor_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/cli/ui"
	"github.com/astro05/AgentBell/internal/doctor"
)

// fixed is a section that shows items.
func fixed(title string, items ...doctor.Item) doctor.Section {
	return doctor.Func(title, func(context.Context) []doctor.Item { return items })
}

func TestRun(t *testing.T) {
	t.Run("SPEC-001-AC-32 the report as text and as JSON", func(t *testing.T) {
		sections := []doctor.Section{
			fixed("First", doctor.Item{Label: "Version", Value: "1.2.3", Status: doctor.StatusOK}),
			fixed("Second", doctor.Item{Label: "Player", Value: "none usable", Status: doctor.StatusWarn, Hint: "do X"}),
			fixed("Third", doctor.Item{Label: "File", Value: "can't be read", Status: doctor.StatusProblem}),
		}

		var out bytes.Buffer
		if problems := doctor.Run(context.Background(), sections, &out, false, ui.Style{}); problems != 1 {
			t.Errorf("Run counts %d problems; want 1", problems)
		}
		want := "" +
			"First\n" +
			"  ✓ Version  1.2.3\n" +
			"\n" +
			"Second\n" +
			"  ! Player  none usable\n" +
			"            → do X\n" +
			"\n" +
			"Third\n" +
			"  ✗ File  can't be read\n" +
			"\n" +
			"✗ 1 problem and 1 warning found.\n"
		if out.String() != want {
			t.Errorf("text report:\n%s\nwant:\n%s", out.String(), want)
		}

		out.Reset()
		doctor.Run(context.Background(), sections, &out, false, ui.Style{Color: true})
		for _, part := range []string{"\x1b[1mFirst\x1b[0m\n", "\x1b[32m✓\x1b[0m Version", "\x1b[33m!\x1b[0m Player",
			"\x1b[36m→\x1b[0m do X", "\x1b[31m✗\x1b[0m File", "\x1b[31m✗\x1b[0m 1 problem and 1 warning found."} {
			if !strings.Contains(out.String(), part) {
				t.Errorf("with colour the report lacks %q:\n%q", part, out.String())
			}
		}

		// Each summary, labels of different lengths, and a value of several lines.
		ok := doctor.Item{Label: "A", Value: "a", Status: doctor.StatusOK}
		warn := doctor.Item{Label: "Longer", Value: "w", Status: doctor.StatusWarn}
		bad := doctor.Item{Label: "B", Value: "b", Status: doctor.StatusProblem}
		for _, c := range []struct {
			items []doctor.Item
			want  string
		}{
			{[]doctor.Item{ok, {Label: "Info", Value: "i", Status: doctor.StatusInfo}}, "✓ No problems found."},
			{[]doctor.Item{ok, warn}, "! 1 warning found."},
			{[]doctor.Item{warn, warn}, "! 2 warnings found."},
			{[]doctor.Item{bad, bad}, "✗ 2 problems found."},
			{[]doctor.Item{bad, warn, warn}, "✗ 1 problem and 2 warnings found."},
		} {
			out.Reset()
			doctor.Run(context.Background(), []doctor.Section{fixed("S", c.items...)}, &out, false, ui.Style{})
			if !strings.HasSuffix(out.String(), "\n\n"+c.want+"\n") {
				t.Errorf("the report of %v ends:\n%s\nwant the summary %q", c.items, out.String(), c.want)
			}
		}
		out.Reset()
		doctor.Run(context.Background(), []doctor.Section{fixed("S", ok,
			doctor.Item{Label: "Lines", Value: "one\ntwo\n", Status: doctor.StatusInfo, Hint: "h"},
			doctor.Item{Label: "Empty", Status: doctor.StatusOK})}, &out, false, ui.Style{})
		want = "S\n" +
			"  ✓ A      a\n" +
			"  ℹ Lines  one\n" +
			"           two\n" +
			"           → h\n" +
			"  ✓ Empty\n" +
			"\n" +
			"✓ No problems found.\n"
		if out.String() != want {
			t.Errorf("padded labels and further lines:\n%q\nwant:\n%q", out.String(), want)
		}

		out.Reset()
		if problems := doctor.Run(context.Background(), sections, &out, true, ui.Style{}); problems != 1 {
			t.Errorf("Run --json counts %d problems; want 1", problems)
		}
		var doc struct {
			SchemaVersion int `json:"schemaVersion"`
			Sections      []struct {
				Title string        `json:"title"`
				Items []doctor.Item `json:"items"`
			} `json:"sections"`
			Problems int `json:"problems"`
		}
		dec := json.NewDecoder(&out)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&doc); err != nil {
			t.Fatalf("the JSON report doesn't parse: %v", err)
		}
		if dec.More() {
			t.Error("the JSON report is followed by more")
		}
		if doc.SchemaVersion != 1 || doc.Problems != 1 || len(doc.Sections) != 3 {
			t.Fatalf("JSON report %+v; want schemaVersion 1, three sections, problems 1", doc)
		}
		for i, title := range []string{"First", "Second", "Third"} {
			if doc.Sections[i].Title != title || len(doc.Sections[i].Items) != 1 {
				t.Errorf("section %d is %+v; want %q with its one item", i, doc.Sections[i], title)
			}
		}
		if it := doc.Sections[1].Items[0]; it.Status != doctor.StatusWarn || it.Hint != "do X" {
			t.Errorf("the warn item is %+v", it)
		}
	})

	t.Run("SPEC-001-AC-33 a section that blocks shows a problem and the report goes on", func(t *testing.T) {
		blocking := doctor.Func("Blocking", func(ctx context.Context) []doctor.Item {
			<-ctx.Done()
			time.Sleep(time.Hour) // and does not even return then
			return nil
		})
		sections := []doctor.Section{
			fixed("Before", doctor.Item{Label: "A", Value: "a", Status: doctor.StatusOK}, doctor.Item{Label: "B", Value: "b", Status: doctor.StatusInfo}),
			blocking,
			fixed("After", doctor.Item{Label: "C", Value: "c", Status: doctor.StatusOK}),
		}
		var out bytes.Buffer
		started := time.Now()
		problems := doctor.Run(context.Background(), sections, &out, true, ui.Style{})
		if took := time.Since(started); took > 2500*time.Millisecond {
			t.Errorf("Run took %v; want 2.5 s at most", took)
		}
		var doc struct {
			Sections []struct {
				Title string        `json:"title"`
				Items []doctor.Item `json:"items"`
			} `json:"sections"`
			Problems int `json:"problems"`
		}
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		if problems != 1 || doc.Problems != 1 || len(doc.Sections) != 3 {
			t.Fatalf("report %+v (Run said %d problems); want three sections and one problem", doc, problems)
		}
		if got := doc.Sections[1].Items; len(got) != 1 || got[0].Status != doctor.StatusProblem || got[0].Value != "did not finish within 2 s" {
			t.Errorf("the blocking section shows %+v; want one problem item %q", got, "did not finish within 2 s")
		}
		if len(doc.Sections[0].Items) != 2 || len(doc.Sections[2].Items) != 1 {
			t.Errorf("the other sections are not complete: %+v", doc.Sections)
		}
	})
}

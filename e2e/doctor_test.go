// SPDX-License-Identifier: MIT

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// doctorItem and doctorReport are the `doctor --json` document (SPEC-001 §3.1).
type (
	doctorItem struct {
		Label  string `json:"label"`
		Value  string `json:"value"`
		Status string `json:"status"`
		Hint   string `json:"hint"`
	}
	doctorReport struct {
		SchemaVersion int `json:"schemaVersion"`
		Sections      []struct {
			Title string       `json:"title"`
			Items []doctorItem `json:"items"`
		} `json:"sections"`
		Problems int `json:"problems"`
	}
)

// doctor runs `agentbell doctor --json` with environ and returns its report.
func doctor(t *testing.T, environ []string) doctorReport {
	t.Helper()
	r := runIn(t, environ, agentbell, "doctor", "--json")
	var doc doctorReport
	dec := json.NewDecoder(strings.NewReader(r.stdout))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil || r.code != 0 {
		t.Fatalf("doctor --json: exit %d, stdout %q, stderr %q (%v); want exit 0 and the report", r.code, r.stdout, r.stderr, err)
	}
	return doc
}

// section returns the items of the section titled title.
func (d doctorReport) section(t *testing.T, title string) []doctorItem {
	t.Helper()
	for _, s := range d.Sections {
		if s.Title == title {
			return s.Items
		}
	}
	t.Fatalf("the report has no section %q", title)
	return nil
}

// item returns the item labelled label of items.
func item(items []doctorItem, label string) (doctorItem, bool) {
	i := slices.IndexFunc(items, func(it doctorItem) bool { return it.Label == label })
	if i < 0 {
		return doctorItem{}, false
	}
	return items[i], true
}

func TestDoctor(t *testing.T) {
	t.Run("SPEC-001-AC-34 doctor explains the program, the configuration and the log", func(t *testing.T) {
		home := t.TempDir()
		environ, file := configIn(home)
		writeFile(t, file, `{"cooldownSeconds": 99}`) // one bad value
		var log strings.Builder
		for i := 1; i <= 30; i++ {
			fmt.Fprintf(&log, "time=2026-12-09T10:00:00Z level=info cmd=notify outcome=entry-%02d\n", i)
		}
		writeFile(t, logFile(home), log.String())

		doc := doctor(t, environ)
		var titles []string
		for _, s := range doc.Sections {
			titles = append(titles, s.Title)
		}
		if want := []string{"AgentBell", "Configuration", "Alert", "Phone", "Agents", "Tray", "Log"}; !slices.Equal(titles, want) {
			t.Errorf("sections %q; want %q", titles, want)
		}

		ab := doc.section(t, "AgentBell")
		if it, ok := item(ab, "Version"); !ok || !strings.HasPrefix(it.Value, "dev") {
			t.Errorf("AgentBell's version is %+v; want dev, as built here", it)
		}
		if it, ok := item(ab, "Program"); !ok || !sameFile(it.Value, agentbell) {
			t.Errorf("AgentBell's program is %+v; want %s", it, agentbell)
		}

		cfg := doc.section(t, "Configuration")
		if it, ok := item(cfg, "File"); !ok || it.Value != file {
			t.Errorf("the configuration file is %+v; want %s", it, file)
		}
		if it, ok := item(cfg, "Exists"); !ok || it.Value != "yes" {
			t.Errorf("Exists is %+v; want yes", it)
		}
		if it, ok := item(cfg, "sound.enabled"); !ok || it.Value != "true (default)" {
			t.Errorf("the effective sound.enabled is %+v; want true (default)", it)
		}
		problem := slices.IndexFunc(cfg, func(it doctorItem) bool {
			return it.Label == "cooldownSeconds" && it.Status == "problem" && strings.Contains(it.Value, "E_CONFIG_VALUE")
		})
		if problem < 0 || doc.Problems < 1 {
			t.Errorf("the configuration's items %+v, %d problems; want cooldownSeconds as a problem with E_CONFIG_VALUE", cfg, doc.Problems)
		}

		logItems := doc.section(t, "Log")
		if it, ok := item(logItems, "File"); !ok || it.Value != logFile(home) || it.Status != "ok" {
			t.Errorf("the log file is %+v; want %s, ok", it, logFile(home))
		}
		if it, ok := item(logItems, "Size"); !ok || it.Value != fmt.Sprintf("%d bytes", log.Len()) {
			t.Errorf("the log's size is %+v; want %d bytes", it, log.Len())
		}
		last, ok := item(logItems, "Last 20 lines")
		if !ok || strings.Count(last.Value, "\n") != 19 || !strings.Contains(last.Value, "entry-11") || !strings.HasSuffix(last.Value, "entry-30") ||
			strings.Contains(last.Value, "entry-10") {
			t.Errorf("the log's last lines are %+v; want entries 11 to 30", last)
		}

		// The same as text, with a mark on each item and the summary last.
		r := runIn(t, environ, agentbell, "doctor")
		if r.code != 0 || r.stderr != "" {
			t.Fatalf("doctor: exit %d, stderr %q; want exit 0 and nothing on stderr", r.code, r.stderr)
		}
		for _, want := range []string{"AgentBell\n", "Configuration\n", file, "✗ cooldownSeconds", "E_CONFIG_VALUE", "Log\n", "entry-30"} {
			if !strings.Contains(r.stdout, want) {
				t.Errorf("the text report lacks %q:\n%s", want, r.stdout)
			}
		}
		if lines := strings.Split(strings.TrimSuffix(r.stdout, "\n"), "\n"); !strings.HasPrefix(lines[len(lines)-1], "✗ ") ||
			!strings.HasSuffix(lines[len(lines)-1], " found.") || !strings.Contains(lines[len(lines)-1], fmt.Sprintf("%d problem", doc.Problems)) {
			t.Errorf("the text report's last line is %q; want ✗ and %d problems found", lines[len(lines)-1], doc.Problems)
		}
		if strings.Contains(r.stdout, "entry-10\n") {
			t.Errorf("the text report shows more than the last 20 lines of the log:\n%s", r.stdout)
		}
	})
}

// sameFile reports whether a and b name the same file.
func sameFile(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

func TestDoctorPause(t *testing.T) {
	t.Run("SPEC-001-AC-63 doctor --pause waits for Enter at a terminal only", func(t *testing.T) {
		environ := isolatedEnv(t.TempDir())
		if hasPty {
			code, shown := answerAtTerminal(t, environ, agentbell, "Press Enter to close.", "\r", "doctor", "--pause")
			if code != 0 || !strings.Contains(shown, "Press Enter to close.") || strings.Index(shown, "Press Enter") < strings.Index(shown, "AgentBell") {
				t.Errorf("at a terminal: exit %d, shown %q", code, shown)
			}
		}
		r := runIn(t, environ, agentbell, "doctor", "--pause")
		if r.code != 0 || strings.Contains(r.stdout, "Press Enter") || !strings.Contains(r.stdout, "AgentBell") {
			t.Errorf("stdin not a terminal: exit %d, %q, %q", r.code, r.stdout, r.stderr)
		}
		if r := runIn(t, environ, agentbell, "doctor", "--pause", "--json"); r.code != 2 || !strings.Contains(r.stderr, "(E_USAGE)") {
			t.Errorf("--pause --json: exit %d, %q; want E_USAGE, exit 2", r.code, r.stderr)
		}
	})
}

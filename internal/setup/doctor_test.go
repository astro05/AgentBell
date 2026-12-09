// SPDX-License-Identifier: MIT

package setup_test

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/doctor"
	"github.com/astro05/AgentBell/internal/setup/edit"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

// agentsSection runs `agentbell doctor --json` in the box and returns its Agents section.
func (b box) agentsSection(t *testing.T) []doctor.Item {
	t.Helper()
	got := b.run(t, "doctor", "--json")
	if got.exit != 0 {
		t.Fatalf("doctor: exit %d, stderr %q", got.exit, got.stderr)
	}
	var doc struct {
		Sections []struct {
			Title string        `json:"title"`
			Items []doctor.Item `json:"items"`
		} `json:"sections"`
	}
	if err := json.Unmarshal([]byte(got.stdout), &doc); err != nil {
		t.Fatalf("doctor --json: %v\n%s", err, got.stdout)
	}
	for _, s := range doc.Sections {
		if s.Title == "Agents" {
			return s.Items
		}
	}
	t.Fatalf("doctor has no Agents section:\n%s", got.stdout)
	return nil
}

// everything is every file below the box's home, with its content.
func (b box) everything(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(b.home, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		files[path] = string(content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestDoctorSection(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-30 the Agents section shows each Hook, its problems and the Agents' own notifications", func(t *testing.T) {
		installed := fakeJSON()
		installed.Own = []string{"Fake tui.notifications"}
		stale := &setuptest.Fake{ID: "fake-stale", Name: "Fake Stale", Format: edit.FormatJSON, Argv: true, File: ".fake-stale/settings.json"}
		line := fakeLine()
		b := newBox(t, installed, stale, line)

		// fake-stale is set up from a folder that is deleted later.
		old := filepath.Join(b.home, "Downloads", "agentbell")
		b.write(t, "Downloads/agentbell", []byte{})
		b.exe = old
		if got := b.run(t, "setup", "--agents", "fake-stale", "--yes"); got.exit != 0 {
			t.Fatalf("setup fake-stale: exit %d, stderr %q", got.exit, got.stderr)
		}
		if err := os.Remove(old); err != nil {
			t.Fatal(err)
		}
		b.exe = ""
		// fake-line's Hook calls agentbell by name, and agentbell isn't on PATH: setup warns.
		if got := b.run(t, "setup", "--agents", "fake-json,fake-line", "--yes"); got.exit != 0 {
			t.Fatalf("setup: exit %d, stderr %q", got.exit, got.stderr)
		}

		before := b.everything(t)
		items := b.agentsSection(t)
		if after := b.everything(t); !maps.Equal(before, after) {
			t.Errorf("doctor wrote files: before %v, after %v", slices.Sorted(maps.Keys(before)), slices.Sorted(maps.Keys(after)))
		}

		byAgent := map[string][]doctor.Item{}
		for _, it := range items {
			byAgent[it.Label] = append(byAgent[it.Label], it)
		}
		if got := byAgent["Fake JSON"]; len(got) != 2 || got[0].Status != doctor.StatusOK ||
			!strings.Contains(got[0].Value, "installed") || !strings.Contains(got[0].Value, filepath.FromSlash(installed.File)) {
			t.Errorf("Fake JSON: %+v; want its Hook installed in its file, then its own notification", got)
		} else if own := got[1]; own.Status != doctor.StatusInfo || !strings.Contains(own.Value, "Fake tui.notifications") || !strings.Contains(own.Value, "you may hear two sounds") {
			t.Errorf("Fake JSON's own notification: %+v; want info naming it, with \"you may hear two sounds\"", own)
		}
		if got := byAgent["Fake Stale"]; len(got) != 1 || got[0].Status != doctor.StatusProblem || !strings.Contains(got[0].Value, "stale") ||
			!strings.Contains(got[0].Hint, "run 'agentbell setup' again") {
			t.Errorf("Fake Stale: %+v; want one problem item, stale, with what to do", got)
		}
		if got := byAgent["Fake Line"]; len(got) != 1 || got[0].Status != doctor.StatusProblem || !strings.Contains(got[0].Value, "E_NOT_ON_PATH") ||
			!strings.Contains(got[0].Hint, "PATH") {
			t.Errorf("Fake Line: %+v; want one problem item, not on PATH, with what to do", got)
		}
	})
}

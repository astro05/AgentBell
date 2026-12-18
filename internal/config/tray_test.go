// SPDX-License-Identifier: MIT

package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestTraySettings(t *testing.T) {
	t.Run("SPEC-001-AC-64 tray.taskbarCounts is true by default, set and unset like any bool, and a bad value falls back", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.json")

		c, problems := Load(path)
		if !c.Tray.TaskbarCounts || len(problems) != 0 {
			t.Fatalf("no file: TaskbarCounts = %v, problems %v; want true and none", c.Tray.TaskbarCounts, problems)
		}
		if !slices.Contains(Keys(), "tray.taskbarCounts") {
			t.Errorf("Keys() = %q; want tray.taskbarCounts among them", Keys())
		}
		var listed bool
		for _, s := range c.Settings() {
			listed = listed || s.Key == "tray.taskbarCounts"
		}
		if !listed {
			t.Error("Settings() leaves out tray.taskbarCounts")
		}

		if err := Set(path, "tray.taskbarCounts", "false"); err != nil {
			t.Fatal(err)
		}
		c, problems = Load(path)
		if v, err := Get(c, "tray.taskbarCounts"); c.Tray.TaskbarCounts || len(problems) != 0 || v != false || err != nil {
			t.Errorf("after set false: TaskbarCounts %v, Get %v (%v), problems %v; want false", c.Tray.TaskbarCounts, v, err, problems)
		}
		if err := Set(path, "tray.taskbarCounts", "maybe"); err == nil {
			t.Error("Set tray.taskbarCounts maybe succeeded; want a value error")
		}
		if err := Unset(path, "tray.taskbarCounts"); err != nil {
			t.Fatal(err)
		}
		if c, _ = Load(path); !c.Tray.TaskbarCounts {
			t.Error("after unset: TaskbarCounts false; want the default, true")
		}

		if err := os.WriteFile(path, []byte(`{"tray": {"taskbarCounts": "no", "other": 1}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		c, problems = Load(path)
		var keys []string
		for _, p := range problems {
			keys = append(keys, p.Key+" "+p.Code)
		}
		if !c.Tray.TaskbarCounts || len(problems) != 2 {
			t.Errorf("bad file: TaskbarCounts %v, problems %q; want true, a value problem and an unknown key", c.Tray.TaskbarCounts, keys)
		}
	})
}

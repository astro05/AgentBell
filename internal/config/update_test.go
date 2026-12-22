// SPDX-License-Identifier: MIT

package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestUpdateSettings(t *testing.T) {
	t.Run("SPEC-001-AC-70 update.check is true by default, set and unset like any bool, and a bad value falls back", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.json")

		c, problems := Load(path)
		if !c.Update.Check || len(problems) != 0 {
			t.Fatalf("no file: Check = %v, problems %v; want true and none", c.Update.Check, problems)
		}
		if !slices.Contains(Keys(), "update.check") {
			t.Errorf("Keys() = %q; want update.check among them", Keys())
		}
		var listed bool
		for _, s := range c.Settings() {
			listed = listed || s.Key == "update.check"
		}
		if !listed {
			t.Error("Settings() leaves out update.check")
		}

		if err := Set(path, "update.check", "false"); err != nil {
			t.Fatal(err)
		}
		c, problems = Load(path)
		if v, err := Get(c, "update.check"); c.Update.Check || len(problems) != 0 || v != false || err != nil {
			t.Errorf("after set false: Check %v, Get %v (%v), problems %v; want false", c.Update.Check, v, err, problems)
		}
		if err := Set(path, "update.check", "maybe"); err == nil {
			t.Error("Set update.check maybe succeeded; want a value error")
		}
		if err := Unset(path, "update.check"); err != nil {
			t.Fatal(err)
		}
		if c, _ = Load(path); !c.Update.Check {
			t.Error("after unset: Check false; want the default, true")
		}

		if err := os.WriteFile(path, []byte(`{"update": {"check": "no", "other": 1}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		c, problems = Load(path)
		var keys []string
		for _, p := range problems {
			keys = append(keys, p.Key+" "+p.Code)
		}
		if !c.Update.Check || len(problems) != 2 {
			t.Errorf("bad file: Check %v, problems %q; want true, a value problem and an unknown key", c.Update.Check, keys)
		}
	})
}

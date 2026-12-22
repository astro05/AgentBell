// SPDX-License-Identifier: MIT

package tray_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"

	"github.com/astro05/AgentBell/internal/tray"
)

func TestLoginEntryRepair(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-53 a Tray that starts rewrites its login entry of 0.20.1 and before", func(t *testing.T) {
		const key = `Software\AgentBell-test\Run`
		t.Cleanup(tray.SetRunKey(key))
		t.Cleanup(func() {
			_ = registry.DeleteKey(registry.CURRENT_USER, key)
			_ = registry.DeleteKey(registry.CURRENT_USER, `Software\AgentBell-test`)
		})
		// entryAfter is the Run value after a Tray started with before as its entry ("": none).
		entryAfter := func(t *testing.T, m *machine, before string) (string, bool) {
			t.Helper()
			k, _, err := registry.CreateKey(registry.CURRENT_USER, key, registry.QUERY_VALUE|registry.SET_VALUE)
			if err != nil {
				t.Fatal(err)
			}
			defer k.Close()
			_ = k.DeleteValue("AgentBell")
			if before != "" {
				if err := k.SetStringValue("AgentBell", before); err != nil {
					t.Fatal(err)
				}
			}
			m.foreground(t)
			got, _, err := k.GetStringValue("AgentBell")
			if err != nil && !errors.Is(err, registry.ErrNotExist) {
				t.Fatal(err)
			}
			return got, err == nil
		}

		t.Run("its own", func(t *testing.T) {
			m := newMachine(t)
			exe := filepath.Join(m.home, "bin", "agentbell")
			want := `"` + os.Getenv("SystemRoot") + `\System32\conhost.exe" --headless "` + exe + `" tray --foreground`
			if got, _ := entryAfter(t, m, `"`+exe+`" tray --foreground`); !strings.EqualFold(got, want) {
				t.Fatalf("Run value %q, want %q", got, want)
			}
		})
		t.Run("another program's", func(t *testing.T) {
			other := `"C:\Program Files\Other\agentbell.exe" tray --foreground`
			if got, _ := entryAfter(t, newMachine(t), other); got != other {
				t.Fatalf("Run value %q, want it left as %q", got, other)
			}
		})
		t.Run("none", func(t *testing.T) {
			if got, ok := entryAfter(t, newMachine(t), ""); ok {
				t.Fatalf("Run value %q written, want none", got)
			}
		})
	})
}

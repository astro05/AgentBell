// SPDX-License-Identifier: MIT

package tray_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/tray/vscode"
)

func TestVSCodeHelper(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-37 Settings › VS Code terminal tabs installs and removes the helper, and VS Code terminal rows lose their hint", func(t *testing.T) {
		m := newMachine(t)
		m.goos = "windows"
		m.terminal = "VS Code"
		extensions := filepath.Join(m.home, "vscode-extensions")
		installed := filepath.Join(extensions, vscode.ID+"-"+vscode.Version)
		ran := make(chan []string, 4)
		m.runFn = func(argv []string) ([]byte, error) {
			if argv[0] != vscode.Program {
				return nil, errors.New("not here")
			}
			ran <- argv
			switch argv[1] {
			case "--install-extension":
				return nil, os.MkdirAll(installed, 0o700)
			case "--uninstall-extension":
				return nil, os.RemoveAll(installed)
			}
			return nil, errors.New("not here")
		}
		m.writeSession(t, keyOf(1), alert.EventWaiting, time.Now().Add(-time.Minute), 0, 1)
		m.foreground(t)
		m.waitFor(t, "the menu", func() bool { _, ok := m.host.item("Settings", "Sound"); return ok })
		if _, ok := m.host.item("Settings", "VS Code terminal tabs"); ok {
			t.Fatal("offered without VS Code")
		}
		row := func() string {
			for _, it := range m.host.current().Menu {
				if strings.HasPrefix(it.Label, "Claude Code") {
					return it.Label
				}
			}
			return ""
		}
		if !strings.HasSuffix(row(), "(VS Code window)") {
			t.Fatalf("row %q, want the VS Code window hint", row())
		}

		find := func(name string) (string, error) { return "/fake/" + name, nil }
		m.lookPath.Store(&find)
		m.host.click(t, "Mute", "Unmute") // any click draws the menu again
		m.waitFor(t, "the item", func() bool { _, ok := m.host.item("Settings", "VS Code terminal tabs"); return ok })
		if it, _ := m.host.item("Settings", "VS Code terminal tabs"); !it.Checkable || it.Checked {
			t.Fatalf("item %+v, want unchecked", it)
		}
		m.host.click(t, "Settings", "VS Code terminal tabs")
		want := []string{"code", "--install-extension", filepath.Join(m.dirs.Cache, "agentbell-go.vsix"), "--force"}
		if got := <-ran; !slices.Equal(got, want) {
			t.Fatalf("ran %q, want %q", got, want)
		}
		m.waitFor(t, "checked, and the row without its hint", func() bool {
			it, _ := m.host.item("Settings", "VS Code terminal tabs")
			return it.Checked && !strings.Contains(row(), "(VS Code window)") && row() != ""
		})
		if b, err := os.ReadFile(want[2]); err != nil || !strings.Contains(string(b), "extension/extension.js") {
			t.Fatalf("the package isn't written: %v", err)
		}

		m.host.click(t, "Settings", "VS Code terminal tabs")
		if got := <-ran; !slices.Equal(got, []string{"code", "--uninstall-extension", vscode.ID}) {
			t.Fatalf("ran %q, want the uninstall", got)
		}
		m.waitFor(t, "unchecked, and the hint back", func() bool {
			it, _ := m.host.item("Settings", "VS Code terminal tabs")
			return !it.Checked && strings.HasSuffix(row(), "(VS Code window)")
		})
	})
}

func TestVSCodeClaudePanel(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-40 Claude Code rows in VS Code's panel lose their hint with helper 1.1.0; the Tray updates an older helper when it starts", func(t *testing.T) {
		m := newMachine(t)
		m.goos = "windows"
		m.terminal = "-"
		m.chain = []string{"claude.exe", "Code.exe", "Code.exe"}
		extensions := filepath.Join(m.home, "vscode-extensions")
		if err := os.MkdirAll(filepath.Join(extensions, vscode.ID+"-1.0.0"), 0o700); err != nil {
			t.Fatal(err)
		}
		ran := make(chan []string, 4)
		m.runFn = func(argv []string) ([]byte, error) {
			if argv[0] != vscode.Program {
				return nil, errors.New("not here")
			}
			ran <- argv
			return nil, nil // the new folder is made below, after the old hint is seen
		}
		m.writeSession(t, keyOf(1), alert.EventWaiting, time.Now().Add(-time.Minute), 0, 1)
		m.foreground(t)
		row := func() string {
			for _, it := range m.host.current().Menu {
				if strings.HasPrefix(it.Label, "Claude Code") {
					return it.Label
				}
			}
			return ""
		}
		m.waitFor(t, "the row", func() bool { return row() != "" })
		select {
		case got := <-ran:
			if want := []string{"code", "--install-extension", filepath.Join(m.dirs.Cache, "agentbell-go.vsix"), "--force"}; !slices.Equal(got, want) {
				t.Fatalf("ran %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("helper 1.0.0 wasn't updated")
		}
		if !strings.HasSuffix(row(), "(VS Code window)") {
			t.Fatalf("with helper 1.0.0 the row is %q, want the VS Code window hint", row())
		}
		if err := os.MkdirAll(filepath.Join(extensions, vscode.ID+"-"+vscode.Version), 0o700); err != nil {
			t.Fatal(err)
		}
		m.waitFor(t, "the row without its hint", func() bool { return row() != "" && !strings.Contains(row(), "(VS Code window)") })
	})
}

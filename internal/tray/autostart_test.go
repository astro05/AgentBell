// SPDX-License-Identifier: MIT

package tray

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/cli"
)

// autostartEnv is a user whose home and XDG_CONFIG_HOME are folders of the test.
func autostartEnv(t *testing.T) (cli.Env, string) {
	home := t.TempDir()
	getenv := func(name string) string {
		switch name {
		case "HOME", "USERPROFILE":
			return home
		case "XDG_CONFIG_HOME":
			return filepath.Join(home, "xdg")
		}
		return ""
	}
	return cli.Env{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Getenv: getenv}, home
}

func TestAutostart(t *testing.T) {
	exe := filepath.Join("C:", "Program Files", "Agent Bell", "agentbell")
	t.Run("SPEC-Tray-001-AC-18 the login entry is written once, removed, and its failure is E_AUTOSTART_WRITE", func(t *testing.T) {
		goos := []string{"linux", "darwin"}
		if runtime.GOOS == "windows" {
			goos = append(goos, "windows")
			t.Cleanup(SetRunKey(`Software\AgentBell-test\Run`))
		}
		for _, g := range goos {
			t.Run(g, func(t *testing.T) {
				env, home := autostartEnv(t)
				tr := New(Deps{GOOS: g, Exe: func() (string, error) { return exe, nil }})
				entry := autostartFor(g, env)
				t.Cleanup(func() { _ = entry.remove() })

				if err := tr.autostartCommand(env, "on"); err != nil {
					t.Fatalf("on: %v", err)
				}
				if !entry.exists() {
					t.Fatal("no entry after on")
				}
				var stamp os.FileInfo
				if f, ok := entry.(fileEntry); ok {
					want := map[string]string{
						"linux":  filepath.Join(home, "xdg", "autostart", "agentbell-tray.desktop"),
						"darwin": filepath.Join(home, "Library", "LaunchAgents", "io.github.astro05.agentbell.tray.plist"),
					}[g]
					if f.path != want {
						t.Fatalf("entry at %s, want %s", f.path, want)
					}
					b, _ := os.ReadFile(f.path)
					if g == "linux" && !strings.Contains(string(b), `Exec="`+strings.ReplaceAll(exe, `\`, `\\\\`)+`" tray --foreground`) {
						t.Fatalf("desktop file:\n%s", b)
					}
					if g == "darwin" && !strings.Contains(string(b), "<string>tray</string>\n\t\t<string>--foreground</string>") {
						t.Fatalf("plist:\n%s", b)
					}
					stamp, _ = os.Stat(f.path)
				} else {
					r := entry.(registryRun)
					got := readRunValue(t, r.key)
					if want := `"` + os.Getenv("SystemRoot") + `\System32\conhost.exe" --headless "` + exe + `" tray --foreground`; !strings.EqualFold(got, want) {
						t.Fatalf("Run value %q, want %q", got, want)
					}
				}

				if err := tr.autostartCommand(env, "on"); err != nil {
					t.Fatalf("second on: %v", err)
				}
				if f, ok := entry.(fileEntry); ok {
					again, _ := os.Stat(f.path)
					if !again.ModTime().Equal(stamp.ModTime()) {
						t.Fatal("the second on rewrote the entry")
					}
				}
				if err := tr.autostartCommand(env, "off"); err != nil || entry.exists() {
					t.Fatalf("off: %v, exists %v", err, entry.exists())
				}
				if err := tr.autostartCommand(env, "off"); err != nil {
					t.Fatalf("second off: %v", err)
				}
				if err := entry.remove(); err != nil {
					t.Fatalf("remove with none: %v", err)
				}
			})
		}

		t.Run("RemoveAutostart with none", func(t *testing.T) {
			env, _ := autostartEnv(t)
			if err := RemoveAutostart(env); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("not writable", func(t *testing.T) {
			env, home := autostartEnv(t)
			// The autostart folder's parent is a file: nothing can be made under it.
			if err := os.WriteFile(filepath.Join(home, "xdg"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			tr := New(Deps{GOOS: "linux", Exe: func() (string, error) { return exe, nil }})
			err := tr.autostartCommand(env, "on")
			var ce *cli.Error
			if !errors.As(err, &ce) || ce.Code != CodeAutostartWrite || ce.Exit != 1 {
				t.Fatalf("got %v", err)
			}
		})
	})
}

// SPDX-License-Identifier: MIT

package tray_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
	"github.com/astro05/AgentBell/internal/tray"
)

func TestRunDoctor(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-19 Run doctor opens a terminal with doctor --pause, or the report", func(t *testing.T) {
		const exe = "/opt/agent bell/agentbell"
		type call struct {
			goos  string
			path  []string // the programs on PATH
			argv  func(dir string) []string
			check func(t *testing.T, dir string)
		}
		cases := map[string]call{
			"windows": {goos: "windows", argv: func(string) []string {
				return []string{"cmd.exe", "/c", "start", "AgentBell doctor", exe, "doctor", "--pause"}
			}},
			"darwin": {goos: "darwin", argv: func(dir string) []string {
				return []string{"open", filepath.Join(dir, "doctor.command")}
			}, check: func(t *testing.T, dir string) {
				b, err := os.ReadFile(filepath.Join(dir, "doctor.command"))
				if err != nil || string(b) != "#!/bin/sh\nexec '/opt/agent bell/agentbell' doctor --pause\n" {
					t.Fatalf("doctor.command %q, %v", b, err)
				}
				if fi, _ := os.Stat(filepath.Join(dir, "doctor.command")); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o700 {
					t.Fatalf("doctor.command mode %v", fi.Mode().Perm())
				}
			}},
			"linux konsole": {goos: "linux", path: []string{"konsole"}, argv: func(string) []string {
				return []string{"/usr/bin/konsole", "-e", exe, "doctor", "--pause"}
			}},
			"linux nothing": {goos: "linux", path: []string{"xdg-open"}, argv: func(dir string) []string {
				return []string{"/usr/bin/xdg-open", filepath.Join(dir, "doctor.txt")}
			}, check: func(t *testing.T, dir string) {
				if b, err := os.ReadFile(filepath.Join(dir, "doctor.txt")); err != nil || string(b) != "the report\n" {
					t.Fatalf("doctor.txt %q, %v", b, err)
				}
			}},
		}
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				state := t.TempDir()
				env := cli.Env{Dirs: platform.Dirs{State: state}}
				var started [][]string
				start := func(argv []string) error { started = append(started, argv); return nil }
				lookPath := func(name string) (string, error) {
					if slices.Contains(c.path, name) {
						return "/usr/bin/" + name, nil
					}
					return "", exec.ErrNotFound
				}
				report := func(string) ([]byte, error) { return []byte("the report\n"), nil }
				if err := tray.RunDoctor(env, c.goos, exe, start, lookPath, report); err != nil {
					t.Fatal(err)
				}
				dir := filepath.Join(state, "tray")
				if len(started) != 1 || !slices.Equal(started[0], c.argv(dir)) {
					t.Fatalf("started %q, want %q", started, c.argv(dir))
				}
				if c.check != nil {
					c.check(t, dir)
				}
			})
		}

		t.Run("linux, no viewer either", func(t *testing.T) {
			env := cli.Env{Dirs: platform.Dirs{State: t.TempDir()}}
			err := tray.RunDoctor(env, "linux", exe, func([]string) error { return nil },
				func(string) (string, error) { return "", exec.ErrNotFound },
				func(string) ([]byte, error) { return []byte("r"), nil })
			if err == nil || errors.Is(err, exec.ErrNotFound) {
				t.Fatalf("got %v, want the report's place", err)
			}
		})
	})
}

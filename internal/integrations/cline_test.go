// SPDX-License-Identifier: MIT

package integrations_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

func TestCline(t *testing.T) {
	cline := integration(t, "cline")
	ctx := context.Background()
	cmd := setup.HookCommand{Exe: goldenExe}
	// The scripts as setuptest.Run's machine names them.
	taskComplete, user := "Documents/Cline/Hooks/TaskComplete", testdata(t, "cline/TaskComplete")
	if runtime.GOOS == "windows" {
		taskComplete, user = taskComplete+".ps1", testdata(t, "cline/TaskComplete.ps1")
	}
	const (
		unixDone  = "# >>> agentbell >>>\nagentbell notify --agent cline --event done </dev/null || true\n# <<< agentbell <<<\n"
		unixError = "# >>> agentbell >>>\nagentbell notify --agent cline --event error </dev/null || true\n# <<< agentbell <<<\n"
		psDone    = "# >>> agentbell >>>\ntry { $null | agentbell notify --agent cline --event done } catch { }\n# <<< agentbell <<<\n"
	)

	t.Run("SPEC-Integrations-001-AC-35 Cline's hook scripts: new ones, and the user's own with AgentBell's line before theirs", func(t *testing.T) {
		for _, fx := range []setuptest.Fixture{
			{Name: "no Hooks folder", Files: map[string][]byte{"Documents/Cline/Rules/a.md": []byte("# rules\n")}},
			{Name: "the user's own TaskComplete", Files: map[string][]byte{taskComplete: user}},
		} {
			t.Run(fx.Name, func(t *testing.T) { setuptest.Run(t, cline, fx) })
		}

		// Unix: after the user's shebang; a new script is sh, executable.
		unix := system(t.TempDir(), nil)
		unix.GOOS = "linux"
		user := testdata(t, "cline/TaskComplete")
		put(t, unix.Home, map[string][]byte{"Documents/Cline/Hooks/TaskComplete": user})
		changes, err := cline.Install(ctx, unix, cmd)
		if err != nil || len(changes) != 2 {
			t.Fatalf("Install on Unix: %v, changes %+v; want two, TaskComplete and TaskError", err, changes)
		}
		shebang, rest, _ := bytes.Cut(user, []byte("\n"))
		want := string(shebang) + "\n\n" + unixDone + string(rest)
		if changes[0].Path != filepath.Join(unix.Home, "Documents", "Cline", "Hooks", "TaskComplete") || string(changes[0].After) != want {
			t.Errorf("the user's TaskComplete becomes %s:\n%s\nwant AgentBell's lines right after the shebang, the user's lines as they were:\n%s", changes[0].Path, changes[0].After, want)
		}
		wantNew := "#!/bin/sh\n\n" + unixError
		if changes[1].Path != filepath.Join(unix.Home, "Documents", "Cline", "Hooks", "TaskError") || string(changes[1].After) != wantNew || changes[1].Mode != 0o755 {
			t.Errorf("the new TaskError is %s, mode %o:\n%s\nwant mode 755 and\n%s", changes[1].Path, changes[1].Mode, changes[1].After, wantNew)
		}

		// Unix: a shell named through env is a shell; another language's script is a conflict.
		for script, ok := range map[string]bool{
			"#!/usr/bin/env bash\necho hi\n":        true,
			"#!/usr/bin/env -S zsh -f\necho hi\n":   true,
			"#!/usr/bin/env python3\nprint('hi')\n": false,
			"#!/usr/bin/node\nconsole.log(1)\n":     false,
			"echo no shebang\n":                     false,
		} {
			other := system(t.TempDir(), nil)
			other.GOOS = "darwin"
			put(t, other.Home, map[string][]byte{"Documents/Cline/Hooks/TaskComplete": []byte(script)})
			changes, err := cline.Install(ctx, other, cmd)
			var e *edit.Error
			switch {
			case ok && (err != nil || len(changes) != 2):
				t.Errorf("Install over %q: %v, %d changes; want both scripts", script, err, len(changes))
			case !ok && (!errors.As(err, &e) || e.Code != edit.CodeConflict || changes != nil):
				t.Errorf("Install over %q: %v, %d changes; want E_CONFLICT and no change", script, err, len(changes))
			}
		}

		// Windows: a new .ps1, and a user's one with AgentBell's lines first, unless it starts with
		// what PowerShell needs first: then at its end.
		windows := system(t.TempDir(), nil)
		windows.GOOS = "windows"
		changes, err = cline.Install(ctx, windows, cmd)
		if err != nil || len(changes) != 2 {
			t.Fatalf("Install on Windows: %v, changes %+v; want two", err, changes)
		}
		if changes[0].Path != filepath.Join(windows.Home, "Documents", "Cline", "Hooks", "TaskComplete.ps1") || string(changes[0].After) != psDone || changes[0].Mode != 0o644 {
			t.Errorf("the new TaskComplete.ps1 is %s, mode %o:\n%s", changes[0].Path, changes[0].Mode, changes[0].After)
		}
		for script, first := range map[string]bool{
			"Write-Output hi\nexit 0\n":                                          true,
			"# a comment\r\n\r\nWrite-Output hi\r\n":                             true,
			"param($Payload)\nWrite-Output hi\n":                                 false,
			"<#\n.SYNOPSIS\n  my hook\n#>\n[CmdletBinding()]\nparam()\nexit 0\n": false,
			"# requires\nusing namespace System.IO\nexit 0\n":                    false,
		} {
			mine := system(t.TempDir(), nil)
			mine.GOOS = "windows"
			put(t, mine.Home, map[string][]byte{"Documents/Cline/Hooks/TaskComplete.ps1": []byte(script)})
			changes, err := cline.Install(ctx, mine, cmd)
			if err != nil || len(changes) != 2 {
				t.Fatalf("Install over %q: %v, %d changes", script, err, len(changes))
			}
			// The block takes the file's line breaks.
			got, script := strings.ReplaceAll(string(changes[0].After), "\r\n", "\n"), strings.ReplaceAll(script, "\r\n", "\n")
			if first && !strings.HasPrefix(got, psDone) || !first && !strings.HasPrefix(got, script) || !strings.Contains(got, psDone) {
				t.Errorf("Install over %q gives\n%s\nwant AgentBell's lines %s", script, got, map[bool]string{true: "first", false: "after the user's"}[first])
			}
		}
	})

	t.Run("SPEC-Integrations-001-AC-36 the user's script still gets the payload; Documents where the OS has it", func(t *testing.T) {
		// Windows: Documents redirected to OneDrive, as Windows names it.
		windows := system(t.TempDir(), nil)
		windows.GOOS = "windows"
		oneDrive := filepath.Join(windows.Home, "OneDrive", "Documents")
		windows.Documents = func() string { return oneDrive }
		changes, err := cline.Install(ctx, windows, cmd)
		if err != nil || len(changes) != 2 || changes[0].Path != filepath.Join(oneDrive, "Cline", "Hooks", "TaskComplete.ps1") || changes[1].Path != filepath.Join(oneDrive, "Cline", "Hooks", "TaskError.ps1") {
			t.Errorf("Install with Documents in OneDrive: %v, changes %+v; want the scripts in %s", err, changes, filepath.Join(oneDrive, "Cline", "Hooks"))
		}
		if found := cline.Detect(ctx, withDirs(t, windows, filepath.Join(oneDrive, "Cline"))); !found.Installed {
			t.Errorf("Detect with %s: %+v; want installed", filepath.Join(oneDrive, "Cline"), found)
		}

		// This machine's System names no Documents for a HOME that isn't the user's profile, so a
		// test never reaches the real one.
		if docs := setup.NewSystem(runtime.GOOS, t.TempDir(), os.Getenv, nil).Documents(); docs != "" {
			t.Errorf("the System of a temporary HOME names the Documents folder %s; want none", docs)
		}

		// Linux: XDG_DOCUMENTS_DIR from user-dirs.dirs.
		linux := system(t.TempDir(), nil)
		linux.GOOS = "linux"
		put(t, linux.Home, map[string][]byte{".config/user-dirs.dirs": []byte("# written by xdg-user-dirs-update\nXDG_DESKTOP_DIR=\"$HOME/Schreibtisch\"\nXDG_DOCUMENTS_DIR=\"$HOME/Dokumente\"\n")})
		changes, err = cline.Install(ctx, linux, cmd)
		if err != nil || len(changes) != 2 || changes[0].Path != filepath.Join(linux.Home, "Dokumente", "Cline", "Hooks", "TaskComplete") {
			t.Errorf("Install with XDG_DOCUMENTS_DIR: %v, changes %+v; want the scripts in ~/Dokumente/Cline/Hooks", err, changes)
		}

		t.Run("the installed script, run as Cline runs it", func(t *testing.T) {
			home := t.TempDir()
			sys := system(home, nil)
			sys.GOOS = runtime.GOOS
			put(t, home, map[string][]byte{taskComplete: user})
			changes, err := cline.Install(ctx, sys, setup.HookCommand{})
			if err != nil || len(changes) == 0 {
				t.Fatalf("Install: %v", err)
			}
			applied(t, changes)
			script := changes[0].Path
			var argv []string
			var systemPath string
			if runtime.GOOS == "windows" {
				powershell, err := exec.LookPath("powershell.exe")
				if err != nil {
					t.Skip("no PowerShell here")
				}
				argv = []string{powershell, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script}
				root := os.Getenv("SystemRoot")
				systemPath = filepath.Join(root, "System32") + string(os.PathListSeparator) + filepath.Join(root, "System32", "WindowsPowerShell", "v1.0")
			} else {
				argv = []string{"sh", script}
				systemPath = "/usr/bin:/bin"
			}
			payload := `{"clineVersion":"4.1.28","hookName":"TaskComplete","taskId":"abc"}`
			run := func(bin string) (out string, output []byte, err error) {
				out = t.TempDir()
				c := exec.Command(argv[0], argv[1:]...)
				c.Stdin = strings.NewReader(payload)
				c.Env = append(withoutPath(os.Environ()), "PATH="+bin+string(os.PathListSeparator)+systemPath, "CLINE_TEST_OUT="+out,
					recordVariable+"="+filepath.Join(out, "args"), stdinVariable+"="+filepath.Join(out, "stdin"))
				output, err = c.CombinedOutput()
				return out, output, err
			}

			out, output, err := run(fakeAgentbell(t))
			if err != nil {
				t.Fatalf("the script: %v, output %s; want exit 0", err, output)
			}
			args, _ := os.ReadFile(filepath.Join(out, "args"))
			stdin, _ := os.ReadFile(filepath.Join(out, "stdin"))
			got, _ := os.ReadFile(filepath.Join(out, "user.json"))
			// No data on stdin: PowerShell may still write its encoding's byte order mark.
			stdin = bytes.TrimPrefix(stdin, []byte{0xEF, 0xBB, 0xBF})
			if string(args) != "notify\x1f--agent\x1fcline\x1f--event\x1fdone\n" || strings.TrimSpace(string(stdin)) != "" || string(got) != payload {
				t.Errorf("agentbell got %q with stdin %q, the user's lines %q; want notify --agent cline --event done, no stdin, and the whole payload", args, stdin, got)
			}

			// Without agentbell on PATH the user's lines still run, and the script still exits 0.
			out, output, err = run(t.TempDir())
			if got, _ := os.ReadFile(filepath.Join(out, "user.json")); err != nil || string(got) != payload {
				t.Errorf("the script without agentbell: %v, output %s, the user's lines %q; want exit 0 and the whole payload", err, output, got)
			}
		})
	})
}

// withDirs is sys with the folders made.
func withDirs(t *testing.T, sys setup.System, dirs ...string) setup.System {
	t.Helper()
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return sys
}

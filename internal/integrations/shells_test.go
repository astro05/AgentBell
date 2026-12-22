// SPDX-License-Identifier: MIT

package integrations_test

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/integrations"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// recordVariable names the file the fake agentbell appends its arguments to; stdinVariable the
// file it copies its stdin to.
const (
	recordVariable = "AGENTBELL_TEST_RECORD"
	stdinVariable  = "AGENTBELL_TEST_STDIN"
)

// TestMain lets this test binary stand in for agentbell: started with recordVariable set, it
// appends its arguments to that file, one line per call, copies its stdin when stdinVariable is
// set, and exits.
func TestMain(m *testing.M) {
	if record := os.Getenv(recordVariable); record != "" {
		f, err := os.OpenFile(record, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			_, err = io.WriteString(f, strings.Join(os.Args[1:], "\x1f")+"\n")
			_ = f.Close()
		}
		if path := os.Getenv(stdinVariable); err == nil && path != "" {
			var b []byte
			if b, err = io.ReadAll(os.Stdin); err == nil {
				err = os.WriteFile(path, b, 0o644)
			}
		}
		if err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeAgentbell is a folder holding this test binary as agentbell, to put first on PATH.
func fakeAgentbell(t *testing.T) (bin string) {
	t.Helper()
	bin = t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(bin, "agentbell")
	if runtime.GOOS == "windows" {
		fake += ".exe"
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fake, program, 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// clineLines are the lines Cline's scripts get on this OS, run by sh and bash on Unix and by
// PowerShell on Windows, and the argv each must give.
func clineLines(t *testing.T) (lines, want []string) {
	t.Helper()
	sys := system(t.TempDir(), nil)
	sys.GOOS = runtime.GOOS
	changes, err := integration(t, "cline").Install(context.Background(), sys, setup.HookCommand{})
	if err != nil || len(changes) != 2 {
		t.Fatalf("Cline's Install: %v, %d changes", err, len(changes))
	}
	for i, e := range []alert.Event{alert.EventDone, alert.EventError} {
		body, ok := edit.HasBlock(changes[i].After)
		if !ok {
			t.Fatalf("Cline's %s has no block", changes[i].Path)
		}
		lines = append(lines, strings.TrimSuffix(body, "\n"))
		want = append(want, strings.Join(alert.NotifyArgs("cline", e), "\x1f"))
	}
	return lines, want
}

// TestShells runs every line Hook through each shell Agents use on this OS (E4).
func TestShells(t *testing.T) {
	t.Run("SPEC-Integrations-001-AC-46 every line Hook gives the same argv in every shell", func(t *testing.T) {
		bin := fakeAgentbell(t)

		// Every line Hook of the catalogue, and the argv each must give; Cline's are the lines of
		// its scripts.
		var lines []string
		var want []string
		for _, in := range integrations.All() {
			id := in.AgentID()
			if in.Unsupported() != "" || slices.Contains(argvForm, id) || slices.Contains(plugins, id) || id == "cline" {
				continue
			}
			for _, e := range []alert.Event{alert.EventDone, alert.EventWaiting, alert.EventError, ""} {
				lines = append(lines, setup.HookCommand{}.Line(id, e))
				want = append(want, strings.Join(alert.NotifyArgs(id, e), "\x1f"))
			}
		}
		script, scriptWant := clineLines(t)

		runShells(t, bin, shells(t, lines, want, script, scriptWant), false)
	})

	t.Run("SPEC-Integrations-001-AC-60 a line Hook by path runs with no agentbell on PATH", func(t *testing.T) {
		// The fake, in a folder whose name has a space, and on no PATH.
		folder := filepath.Join(fakeAgentbell(t), "agent bell")
		if err := os.Mkdir(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		name := "agentbell"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		fake := filepath.Join(folder, name)
		if err := os.Rename(filepath.Join(filepath.Dir(folder), name), fake); err != nil {
			t.Fatal(err)
		}
		cmd := setup.HookCommand{Exe: fake, ByPath: true}

		var lines, want []string
		for _, in := range integrations.All() {
			id := in.AgentID()
			if in.Unsupported() != "" || slices.Contains(argvForm, id) || slices.Contains(plugins, id) {
				continue
			}
			for _, e := range []alert.Event{alert.EventDone, alert.EventWaiting, alert.EventError, alert.EventRunning, ""} {
				line := cmd.Line(id, e)
				if !strings.HasPrefix(line, "'"+fake+"' ") {
					t.Fatalf("the line %q doesn't name %s in quotes", line, fake)
				}
				if id == "cline" {
					line += " </dev/null || true" // its script line on Unix (D9)
				}
				lines = append(lines, line)
				want = append(want, strings.Join(alert.NotifyArgs(id, e), "\x1f"))
			}
		}

		// The shells that run lines where Hooks are by path (macOS and Linux): sh and bash, and zsh
		// where it is installed. On Windows, where Hooks are by name, Git Bash stands in for them.
		all := strings.Join(lines, "\n")
		var found []shell
		for _, sh := range []string{"sh", "bash", "zsh"} {
			path, _ := exec.LookPath(sh)
			if runtime.GOOS == "windows" {
				path = filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", sh+".exe")
				if _, err := os.Stat(path); err != nil {
					path = ""
				}
			}
			switch {
			case path != "" && runtime.GOOS == "windows":
				// From a file: MSYS reads the quotes of a -c argument itself before the shell does.
				script := filepath.Join(t.TempDir(), "lines.sh")
				if err := os.WriteFile(script, []byte(all+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				found = append(found, shell{sh, []string{path, script}, want})
			case path != "":
				found = append(found, shell{sh, []string{path, "-c", all}, want})
			case sh != "zsh" && runtime.GOOS != "windows" && os.Getenv("CI") != "":
				t.Errorf("%s isn't on this runner", sh)
			default:
				t.Logf("%s isn't here: skipped", sh)
			}
		}
		if len(found) == 0 {
			t.Skip("no shell that runs a line by path is here")
		}
		runShells(t, "", found, true)
	})

	t.Run("SPEC-Integrations-001-AC-54 a start hook decides nothing: no deciding field, and its line prints nothing and exits 0", func(t *testing.T) {
		// The fields with which an Agent's hook allows, denies, blocks or changes its action, or
		// picks the tools it runs for.
		deciding := []string{"decision", "permissionDecision", "continue", "matcher", "match", "block", "suppressOutput"}
		// An empty HOME: what holds a start hook (its group, Kiro's entry, the file) is AgentBell's.
		_, changes := installed(t)
		var lines, want []string
		for _, in := range integrations.All() {
			id := in.AgentID()
			if in.Unsupported() != "" || slices.Contains(plugins, id) {
				continue
			}
			starts := 0
			for _, c := range changes[id] {
				entries(t, c, func(obj map[string]any, _ string, holder map[string]any) {
					if !isStartHook(obj) {
						return
					}
					starts++
					for _, key := range deciding {
						_, inHook := obj[key]
						_, inHolder := holder[key]
						if inHook || inHolder {
							t.Errorf("%s: %s: a start hook has the field %q", id, c.Path, key)
						}
					}
				})
			}
			if _, ok := startEvents[id]; ok != (starts > 0) {
				t.Errorf("%s: %d start hooks", id, starts)
			}
			if starts > 0 && !slices.Contains(argvForm, id) {
				lines = append(lines, setup.HookCommand{}.Line(id, alert.EventRunning))
				want = append(want, strings.Join(alert.NotifyArgs(id, alert.EventRunning), "\x1f"))
			}
		}
		runShells(t, fakeAgentbell(t), shells(t, lines, want, nil, nil), true)
	})
}

// isStartHook reports whether obj is a hook that runs AgentBell with the running Event: a line, or
// an argv.
func isStartHook(obj map[string]any) bool {
	if strings.HasSuffix(stringOf(obj["command"]), "--event running") {
		return true
	}
	args, _ := obj["args"].([]any)
	return len(args) > 1 && args[len(args)-1] == "running" && args[len(args)-2] == "--event"
}

// runShells runs each shell, with the fake agentbell of bin first on PATH (none when bin is ""),
// and checks the calls it recorded; silent also wants the shell to print nothing.
func runShells(t *testing.T, bin string, found []shell, silent bool) {
	t.Helper()
	for _, shell := range found {
		t.Run(shell.name, func(t *testing.T) {
			record := filepath.Join(t.TempDir(), "record")
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			run := exec.CommandContext(ctx, shell.argv[0], shell.argv[1:]...)
			path := os.Getenv("PATH")
			if bin != "" {
				path = bin + string(os.PathListSeparator) + path
			}
			run.Env = append(withoutPath(os.Environ()), "PATH="+path, recordVariable+"="+record)
			out, err := run.CombinedOutput()
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if silent && len(out) != 0 {
				t.Errorf("the lines printed %q; want nothing", out)
			}
			b, _ := os.ReadFile(record)
			got := strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n"), "\n")
			if !slices.Equal(got, shell.want) {
				t.Errorf("the fake was called with\n%q\nwant\n%q", got, shell.want)
			}
		})
	}
}

type shell struct {
	name string
	argv []string
	want []string
}

// shells are the shells of this OS that run lines, each with all of them, plus the script lines
// in the shell that runs Cline's scripts (sh and bash on Unix, PowerShell on Windows); on CI every
// one must be there.
func shells(t *testing.T, lines, want, script, scriptWant []string) []shell {
	t.Helper()
	var found []shell
	need := func(name string, path string, want []string, argv ...string) {
		if path == "" {
			if os.Getenv("CI") != "" {
				t.Errorf("%s isn't on this runner", name)
			}
			t.Logf("%s isn't here: skipped", name)
			return
		}
		found = append(found, shell{name, append([]string{path}, argv...), want})
	}
	look := func(name string) string {
		path, _ := exec.LookPath(name)
		return path
	}
	withScript := slices.Concat(lines, script)
	withScriptWant := slices.Concat(want, scriptWant)
	if runtime.GOOS != "windows" {
		all := strings.Join(withScript, "\n")
		need("sh", look("sh"), withScriptWant, "-c", all)
		need("bash", look("bash"), withScriptWant, "-c", all)
		return found
	}
	// Git Bash, not the bash.exe of WSL that may come first on PATH.
	gitBash := filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "bash.exe")
	if _, err := os.Stat(gitBash); err != nil {
		gitBash = ""
	}
	need("Git Bash", gitBash, want, "-c", strings.Join(lines, "\n"))
	powershell := strings.Join(withScript, "; ")
	need("PowerShell 5.1", look("powershell.exe"), withScriptWant, "-NoProfile", "-NonInteractive", "-Command", powershell)
	need("pwsh", look("pwsh.exe"), withScriptWant, "-NoProfile", "-NonInteractive", "-Command", powershell)
	var cmd []string
	for i, line := range lines {
		if i > 0 {
			cmd = append(cmd, "&")
		}
		cmd = append(cmd, strings.Fields(line)...)
	}
	need("cmd", look("cmd.exe"), want, append([]string{"/C"}, cmd...)...)
	return found
}

// withoutPath is env without its PATH, whatever its case on Windows.
func withoutPath(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return strings.EqualFold(strings.SplitN(kv, "=", 2)[0], "PATH") })
}

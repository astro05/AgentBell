// SPDX-License-Identifier: MIT

//go:build windows

package e2e

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// psBox is one Windows user for install.ps1: a profile folder whose path has a space, a temp
// folder of its own, and a registry key of its own that stands in for HKCU\Environment.
type psBox struct {
	home, tmp, record, key string
	g                      *fakeGitHub
	vars                   map[string]string // more variables, or "" to unset one
}

var psKeys atomic.Int64

// newPsBox makes a box whose server serves the fake release v1.2.3 (checksums, when not "",
// replace its checksums.txt), and whose user Path is path, stored as REG_EXPAND_SZ.
func newPsBox(t *testing.T, checksums, path string) *psBox {
	t.Helper()
	root := t.TempDir()
	b := &psBox{
		home:   filepath.Join(root, "home dir"),
		tmp:    filepath.Join(root, "tmp"),
		record: filepath.Join(root, "record"),
		key:    fmt.Sprintf(`Software\AgentBell-e2e-%d-%d`, os.Getpid(), psKeys.Add(1)),
		vars:   map[string]string{},
	}
	for _, dir := range []string{b.home, b.tmp} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, b.key, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	err = key.SetExpandStringValue("Path", path)
	_ = key.Close()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registry.DeleteKey(registry.CURRENT_USER, b.key) })
	if checksums == "" {
		b.g = newFakeGitHub(t, "v"+fakeVersion, installerAssets(t))
	} else {
		b.g = newFakeGitHubSums(t, "v"+fakeVersion, installerAssets(t), checksums)
	}
	return b
}

// dir and exe are where install.ps1 puts agentbell.exe by default.
func (b *psBox) dir() string {
	return filepath.Join(b.home, "AppData", "Local", "Programs", "agentbell")
}
func (b *psBox) exe() string { return filepath.Join(b.dir(), "agentbell.exe") }

// userPath is the box's user Path as stored, and whether it is still REG_EXPAND_SZ.
func (b *psBox) userPath(t *testing.T) (string, bool) {
	t.Helper()
	key, err := registry.OpenKey(registry.CURRENT_USER, b.key, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = key.Close() }()
	value, kind, err := key.GetStringValue("Path")
	if err != nil {
		t.Fatal(err)
	}
	return value, kind == registry.EXPAND_SZ
}

func (b *psBox) environ() []string {
	set := map[string]string{
		"TEMP":                    b.tmp,
		"TMP":                     b.tmp,
		"AGENTBELL_DOWNLOAD_BASE": b.g.URL + "/releases",
		"AGENTBELL_PATH_KEY":      b.key,
		"AGENTBELL_NO_SETUP":      "1",
		fakeAgentbellVar:          b.record,
	}
	for name, value := range b.vars {
		set[name] = value
	}
	// A variable the test set to "" is left out.
	return slices.DeleteFunc(with(isolatedEnv(b.home), set), func(kv string) bool {
		name, value, _ := strings.Cut(kv[1:], "=")
		v, ok := b.vars[kv[:1]+name]
		return ok && v == "" && value == ""
	})
}

// shells are the PowerShells of this machine: Windows PowerShell 5.1, and PowerShell 7 when it
// is installed (CI has both).
func shells(t *testing.T) []string {
	t.Helper()
	var found []string
	for _, name := range []string{"powershell.exe", "pwsh.exe"} {
		if p, err := exec.LookPath(name); err == nil {
			found = append(found, p)
		}
	}
	if len(found) == 0 {
		t.Fatal("no PowerShell on this machine")
	}
	return found
}

func ps1Script(t *testing.T) string {
	t.Helper()
	script, err := filepath.Abs(filepath.Join("..", "install", "install.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	return script
}

// file runs the downloaded script: shell -File install.ps1 args, with stdin redirected.
func (b *psBox) file(t *testing.T, shell string, args ...string) result {
	t.Helper()
	return b.run(t, shell, append([]string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", ps1Script(t)}, args...))
}

// oneLiner runs the script the way `irm … | iex` does, then the PowerShell of after in the same
// session, and exits with $LASTEXITCODE.
func (b *psBox) oneLiner(t *testing.T, shell, after string) result {
	t.Helper()
	command := fmt.Sprintf("iex ([IO.File]::ReadAllText('%s')); %s; exit $LASTEXITCODE", ps1Script(t), after)
	return b.run(t, shell, []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", command})
}

func (b *psBox) run(t *testing.T, shell string, args []string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, args...)
	cmd.Env = b.environ()
	cmd.Stdin = strings.NewReader("")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if ctx.Err() != nil || !errors.As(err, &exit) {
			t.Fatalf("%s %v: %v", shell, args, errors.Join(err, ctx.Err()))
		}
		code = exit.ExitCode()
	}
	// PowerShell itself may use the temp folder; what install.ps1 makes there must be gone.
	entries, _ := os.ReadDir(b.tmp)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "agentbell-install-") {
			t.Errorf("%s left %s in its temp folder", filepath.Base(shell), e.Name())
		}
	}
	return result{stdout: strings.ReplaceAll(stdout.String(), "\r\n", "\n"), stderr: stderr.String(), code: code}
}

func TestInstallPs1(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-18 install.ps1 installs per user, adds the folder to the user Path once and keeps its form", func(t *testing.T) {
		script, err := os.ReadFile(ps1Script(t))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(bytes.ToLower(script), []byte("runas")) {
			t.Error("install.ps1 asks for elevation (RunAs)")
		}
		for _, shell := range shells(t) {
			name := filepath.Base(shell)
			b := newPsBox(t, "", `%USERPROFILE%\bin`)
			after := "[Console]::Out.WriteLine('PATH=' + $env:Path); [Console]::Out.WriteLine('TLS=' + [Net.ServicePointManager]::SecurityProtocol)"
			r := b.oneLiner(t, shell, after)
			lines := strings.Split(strings.TrimSuffix(r.stdout, "\n"), "\n")
			if r.code != 0 || len(lines) != 3 || lines[0] != "AgentBell 1.2.3 installed to "+b.exe() {
				t.Fatalf("%s: exit %d, stdout %q, stderr %q", name, r.code, r.stdout, r.stderr)
			}
			if !slices.ContainsFunc(strings.Split(strings.TrimPrefix(lines[1], "PATH="), ";"), func(e string) bool { return strings.EqualFold(e, b.dir()) }) {
				t.Errorf("%s: the session's Path %q lacks %s", name, lines[1], b.dir())
			}
			if !strings.Contains(lines[2], "Tls12") {
				t.Errorf("%s: %s; want TLS 1.2 on", name, lines[2])
			}
			if _, err := os.Stat(b.exe()); err != nil {
				t.Errorf("%s: %v", name, err)
			}
			if got := b.g.requested(); !slices.Equal(got, []string{"agentbell_windows_amd64.zip"}) {
				t.Errorf("%s: downloaded %q; want agentbell_windows_amd64.zip", name, got)
			}
			if r := b.file(t, shell); r.code != 0 || r.stdout != "AgentBell 1.2.3 installed to "+b.exe()+"\n" {
				t.Errorf("%s, again: exit %d, stdout %q, stderr %q", name, r.code, r.stdout, r.stderr)
			}
			want := `%USERPROFILE%\bin;` + b.dir()
			if got, expand := b.userPath(t); got != want || !expand {
				t.Errorf("%s: user Path %q (REG_EXPAND_SZ %v); want %q, REG_EXPAND_SZ", name, got, expand, want)
			}
		}
	})

	t.Run("SPEC-Distribution-001-AC-19 a checksum that doesn't match installs nothing; ARM64 gets the arm64 build; x86 is refused", func(t *testing.T) {
		for _, shell := range shells(t) {
			name := filepath.Base(shell)
			b := newPsBox(t, strings.Repeat("0", 64)+"  agentbell_windows_amd64.zip\n", "")
			r := b.file(t, shell)
			if r.code != 1 || !strings.Contains(r.stderr, "(E_CHECKSUM)") || r.stdout != "" {
				t.Errorf("%s, a bad checksum: exit %d, stdout %q, stderr %q; want 1, E_CHECKSUM", name, r.code, r.stdout, r.stderr)
			}
			if _, err := os.Stat(b.dir()); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s, a bad checksum: the install folder: %v; want nothing installed", name, err)
			}
			if got, _ := b.userPath(t); got != "" {
				t.Errorf("%s, a bad checksum: user Path %q; want it unchanged", name, got)
			}

			for what, vars := range map[string]map[string]string{
				"ARM64":                 {"PROCESSOR_ARCHITECTURE": "ARM64", "PROCESSOR_ARCHITEW6432": ""},
				"x64 PowerShell on ARM": {"PROCESSOR_ARCHITECTURE": "AMD64", "PROCESSOR_ARCHITEW6432": "ARM64"},
			} {
				b := newPsBox(t, "", "")
				b.vars = vars
				if r := b.file(t, shell); r.code != 0 {
					t.Errorf("%s, %s: exit %d, stderr %q", name, what, r.code, r.stderr)
				}
				if got := b.g.requested(); !slices.Equal(got, []string{"agentbell_windows_arm64.zip"}) {
					t.Errorf("%s, %s: downloaded %q; want agentbell_windows_arm64.zip", name, what, got)
				}
			}

			b = newPsBox(t, "", "")
			b.vars = map[string]string{"PROCESSOR_ARCHITECTURE": "x86", "PROCESSOR_ARCHITEW6432": ""}
			r = b.file(t, shell)
			if r.code != 1 || !strings.Contains(r.stderr, "(E_UNSUPPORTED_PLATFORM)") || len(b.g.paths()) != 0 {
				t.Errorf("%s, x86: exit %d, stderr %q, asked for %q; want 1, E_UNSUPPORTED_PLATFORM, nothing downloaded", name, r.code, r.stderr, b.g.paths())
			}
		}
	})

	t.Run("SPEC-Distribution-001-AC-20 a running agentbell.exe moves aside to .old, which the next run deletes once it is free", func(t *testing.T) {
		shell := shells(t)[0]
		b := newPsBox(t, "", "")
		if r := b.file(t, shell); r.code != 0 {
			t.Fatalf("install: exit %d, stderr %q", r.code, r.stderr)
		}
		before := pinned(t, b.exe())
		running := exec.Command(b.exe(), helperSleep)
		if err := running.Start(); err != nil {
			t.Fatal(err)
		}
		stopped := false
		stop := func() {
			if !stopped {
				stopped = true
				_ = running.Process.Kill()
				_ = running.Wait()
			}
		}
		defer stop()
		if r := b.file(t, shell); r.code != 0 {
			t.Fatalf("again, while agentbell.exe runs: exit %d, stderr %q", r.code, r.stderr)
		}
		old := b.exe() + ".old"
		after, err := os.Stat(b.exe())
		if err != nil || os.SameFile(before, after) {
			t.Fatalf("agentbell.exe was not replaced by a new file (%v)", err)
		}
		if moved, err := os.Stat(old); err != nil || !os.SameFile(before, moved) {
			t.Fatalf("the running agentbell.exe is not agentbell.exe.old (%v)", err)
		}

		// The new agentbell.exe is the real program, which cleans up at its start.
		copyFile(t, agentbell, b.exe())
		environ := isolatedEnv(b.home)
		if r := runIn(t, environ, b.exe(), "version"); r.code != 0 || r.stderr != "" {
			t.Errorf("version while .old is locked: exit %d, stderr %q; want 0 and no message", r.code, r.stderr)
		}
		if _, err := os.Stat(old); err != nil {
			t.Errorf("agentbell.exe.old went while it still ran: %v", err)
		}
		stop()
		if r := runIn(t, environ, b.exe(), "version"); r.code != 0 || r.stderr != "" {
			t.Errorf("version: exit %d, stderr %q", r.code, r.stderr)
		}
		if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("agentbell.exe.old after the next run: %v; want it deleted", err)
		}
	})

	t.Run("SPEC-Distribution-001-AC-21 -Uninstall and AGENTBELL_UNINSTALL=1 remove the hooks, the folder and only its Path entry", func(t *testing.T) {
		shell := shells(t)[0]
		const mine = `%USERPROFILE%\bin;C:\Other Tools`
		for form, uninstall := range map[string]func(b *psBox) result{
			"-Uninstall": func(b *psBox) result { return b.file(t, shell, "-Uninstall") },
			"AGENTBELL_UNINSTALL=1": func(b *psBox) result {
				b.vars = map[string]string{"AGENTBELL_UNINSTALL": "1"}
				return b.oneLiner(t, shell, "$null")
			},
		} {
			b := newPsBox(t, "", mine)
			if r := b.file(t, shell); r.code != 0 {
				t.Fatalf("%s: install: exit %d, stderr %q", form, r.code, r.stderr)
			}
			r := uninstall(b)
			if r.code != 0 || r.stdout != "AgentBell removed from "+b.dir()+"\n" {
				t.Errorf("%s: exit %d, stdout %q, stderr %q", form, r.code, r.stdout, r.stderr)
			}
			if !slices.Contains(recorded(t, b.record), "uninstall --all --purge --yes") {
				t.Errorf("%s: agentbell.exe was asked %q; want uninstall --all --purge --yes", form, recorded(t, b.record))
			}
			if _, err := os.Stat(b.dir()); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s: the install folder: %v; want it removed", form, err)
			}
			if got, expand := b.userPath(t); got != mine || !expand {
				t.Errorf("%s: user Path %q (REG_EXPAND_SZ %v); want %q, REG_EXPAND_SZ", form, got, expand, mine)
			}
		}
	})

	t.Run("SPEC-Distribution-001-AC-42 -Uninstall waits for agentbell.exe to be free, and keeps everything with E_IN_USE when it stays in use", func(t *testing.T) {
		shell := shells(t)[0]
		const mine = `C:\Other Tools`
		for _, tc := range []struct {
			name  string
			sleep string // the milliseconds the program runs on; "": until it is killed
		}{{"ends after 1 s", "1000"}, {"never ends", ""}} {
			b := newPsBox(t, "", mine)
			if r := b.file(t, shell); r.code != 0 {
				t.Fatalf("%s: install: exit %d, stderr %q", tc.name, r.code, r.stderr)
			}
			argv := []string{helperSleep}
			if tc.sleep != "" {
				argv = append(argv, tc.sleep)
			}
			running := exec.Command(b.exe(), argv...)
			if err := running.Start(); err != nil {
				t.Fatal(err)
			}
			exited := make(chan struct{})
			go func() { _ = running.Wait(); close(exited) }()
			r := b.file(t, shell, "-Uninstall")
			if got := recorded(t, b.record); !slices.Contains(got, "uninstall --all --purge --yes") {
				t.Errorf("%s: agentbell.exe was asked %q; want uninstall --all --purge --yes", tc.name, got)
			}
			_, dirErr := os.Stat(b.dir())
			path, _ := b.userPath(t)
			if tc.sleep != "" {
				if r.code != 0 || !errors.Is(dirErr, os.ErrNotExist) {
					t.Errorf("%s: exit %d, stderr %q, folder %v; want 0 and the folder removed once the program ended", tc.name, r.code, r.stderr, dirErr)
				}
				<-exited
				continue
			}
			select {
			case <-exited:
				t.Errorf("%s: the program ended", tc.name)
			default:
			}
			_ = running.Process.Kill()
			<-exited
			wantErr := "agentbell installer: agentbell.exe is in use; close the AgentBell tray (agentbell tray --stop) and run this again (E_IN_USE)"
			if r.code != 1 || !strings.Contains(r.stderr, wantErr) || dirErr != nil || !strings.Contains(path, b.dir()) {
				t.Errorf("%s: exit %d, stderr %q, folder %v, Path %q; want 1, E_IN_USE, the folder and its Path entry kept", tc.name, r.code, r.stderr, dirErr, path)
			}
		}
	})

	t.Run("SPEC-Distribution-001-AC-22 PSScriptAnalyzer finds no errors; without a terminal there is no prompt", func(t *testing.T) {
		shell := shells(t)[0]
		b := newPsBox(t, "", "")
		b.vars = map[string]string{"AGENTBELL_NO_SETUP": ""}
		r := b.file(t, shell)
		if r.code != 0 || !strings.Contains(r.stderr, "Run: agentbell setup") || strings.Contains(r.stdout+r.stderr, "Set up AgentBell") {
			t.Errorf("stdin redirected: exit %d, stdout %q, stderr %q; want no prompt and Run: agentbell setup", r.code, r.stdout, r.stderr)
		}
		if slices.Contains(recorded(t, b.record), "setup") {
			t.Error("agentbell setup ran without being asked for")
		}

		all := shells(t)
		analyze := exec.Command(all[len(all)-1], "-NoProfile", "-NonInteractive", "-Command",
			"if (-not (Get-Module -ListAvailable PSScriptAnalyzer)) { exit 3 }; "+
				"$found = @(Invoke-ScriptAnalyzer -Path $env:SCRIPT -Severity Error); $found | Format-List | Out-String -Width 200 | Write-Output; exit $found.Count")
		analyze.Env = append(os.Environ(), "SCRIPT="+ps1Script(t))
		out, err := analyze.CombinedOutput()
		var exit *exec.ExitError
		switch {
		case errors.As(err, &exit) && exit.ExitCode() == 3:
			if os.Getenv("CI") != "" {
				t.Fatal("PSScriptAnalyzer is not installed; CI installs it before the tests")
			}
			t.Log("PSScriptAnalyzer is not installed here; CI runs it")
		case err != nil:
			t.Errorf("PSScriptAnalyzer: %v\n%s", err, out)
		}
	})
}

// pinned is path's file as it is now: on Windows, os.Stat reads a file's identity from its path
// only when os.SameFile first needs it, which would be the file that has the name by then.
func pinned(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.SameFile(info, info)
	return info
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(to)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

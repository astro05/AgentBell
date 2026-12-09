// SPDX-License-Identifier: MIT

//go:build !windows

package e2e

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// shBox is one machine for install.sh: a home folder whose path has a space, a temp folder of its
// own (it must be empty again after every run), and fake uname, sysctl and sudo first on PATH.
type shBox struct {
	home, tmp, fakes, record string
	g                        *fakeGitHub
	vars                     map[string]string // more variables, or "" to unset one
	path                     string            // PATH; "": the fakes, then the test's own PATH
	shell                    string            // the shell that runs the script; "": sh
}

const fakeUname = `#!/bin/sh
case "$1" in
-m) echo "${FAKE_UNAME_M:-x86_64}" ;;
*) echo "${FAKE_UNAME_S:-Linux}" ;;
esac
`

const fakeSysctl = `#!/bin/sh
echo "${FAKE_TRANSLATED:-0}"
`

// newShBox makes a box whose server serves the fake release v1.2.3; checksums, when not "",
// replace the release's checksums.txt.
func newShBox(t *testing.T, checksums string) *shBox {
	t.Helper()
	root := t.TempDir()
	b := &shBox{
		home:   filepath.Join(root, "home dir"),
		tmp:    filepath.Join(root, "tmp"),
		fakes:  filepath.Join(root, "fakes"),
		record: filepath.Join(root, "record"),
		vars:   map[string]string{},
	}
	for _, dir := range []string{b.home, b.tmp, b.fakes} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for name, script := range map[string]string{"uname": fakeUname, "sysctl": fakeSysctl, "sudo": "#!/bin/sh\necho sudo \"$@\" >>\"$FAKE_RECORD\"\nexit 1\n"} {
		if err := os.WriteFile(filepath.Join(b.fakes, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	assets := installerAssets(t)
	if checksums == "" {
		b.g = newFakeGitHub(t, "v"+fakeVersion, assets)
	} else {
		b.g = newFakeGitHubSums(t, "v"+fakeVersion, assets, checksums)
	}
	return b
}

// bin is where install.sh puts agentbell by default.
func (b *shBox) bin() string { return filepath.Join(b.home, ".local", "bin", "agentbell") }

// environ is the environment of one run.
func (b *shBox) environ() []string {
	path := b.path
	if path == "" {
		path = b.fakes + ":" + os.Getenv("PATH")
	}
	set := map[string]string{
		"PATH":                    path,
		"TMPDIR":                  b.tmp,
		"SHELL":                   "/bin/sh",
		"AGENTBELL_DOWNLOAD_BASE": b.g.URL + "/releases",
		"AGENTBELL_NO_SETUP":      "1",
		fakeAgentbellVar:          b.record,
		"FAKE_RECORD":             b.record,
	}
	for name, value := range b.vars {
		set[name] = value
	}
	// A variable the test set to "" is left out.
	return slices.DeleteFunc(with(isolatedEnv(b.home), set), func(kv string) bool {
		name, value, _ := strings.Cut(kv, "=")
		v, ok := b.vars[name]
		return ok && v == "" && value == ""
	})
}

// install runs install.sh with args, stdin empty; with setsid, in a session of its own without
// a terminal.
func (b *shBox) install(t *testing.T, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), runTimeout)
	defer cancel()
	shell := b.shell
	if shell == "" {
		shell = "sh"
	}
	script, err := filepath.Abs(filepath.Join("..", "install", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	shellPath, err := exec.LookPath(shell)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, shellPath, append([]string{script}, args...)...)
	cmd.Env = b.environ()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // no /dev/tty
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if ctx.Err() != nil || !errors.As(err, &exit) {
			t.Fatalf("install.sh %v: %v", args, errors.Join(err, ctx.Err()))
		}
		code = exit.ExitCode()
	}
	r := result{code: code, stdout: stdout.String(), stderr: stderr.String()}
	if left := emptyDir(b.tmp); left != "" {
		t.Errorf("install.sh %v left %s in its temp folder", args, left)
	}
	return r
}

func TestInstallSh(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-09 install.sh picks the build of the platform, checks it and installs it", func(t *testing.T) {
		shells := []string{"sh"}
		if _, err := exec.LookPath("dash"); err == nil {
			shells = append(shells, "dash")
		}
		for _, shell := range shells {
			for _, c := range []struct{ s, m, translated, want string }{
				{"Linux", "x86_64", "0", "agentbell_linux_amd64.tar.gz"},
				{"Linux", "aarch64", "0", "agentbell_linux_arm64.tar.gz"},
				{"Darwin", "arm64", "0", "agentbell_darwin_arm64.tar.gz"},
				{"Darwin", "x86_64", "1", "agentbell_darwin_arm64.tar.gz"}, // Rosetta
			} {
				b := newShBox(t, "")
				b.shell = shell
				b.vars = map[string]string{"FAKE_UNAME_S": c.s, "FAKE_UNAME_M": c.m, "FAKE_TRANSLATED": c.translated}
				r := b.install(t)
				what := shell + " " + c.s + "/" + c.m
				if r.code != 0 || r.stdout != "AgentBell 1.2.3 installed to "+b.bin()+"\n" {
					t.Errorf("%s: exit %d, stdout %q, stderr %q", what, r.code, r.stdout, r.stderr)
					continue
				}
				if got := b.g.requested(); !slices.Equal(got, []string{c.want}) {
					t.Errorf("%s: downloaded %q; want %s", what, got, c.want)
				}
				if info, err := os.Stat(b.bin()); err != nil || info.Mode().Perm() != 0o755 {
					t.Errorf("%s: %s: %v, %v; want mode 0755", what, b.bin(), info, err)
				}
				for _, line := range recorded(t, b.record) {
					if strings.HasPrefix(line, "sudo") {
						t.Errorf("%s: install.sh ran %s", what, line)
					}
				}
			}
		}
	})

	t.Run("SPEC-Distribution-001-AC-10 a checksum that doesn't match, or is missing, installs nothing", func(t *testing.T) {
		for name, sums := range map[string]string{
			"another checksum": strings.Repeat("0", 64) + "  agentbell_linux_amd64.tar.gz\n",
			"no line":          strings.Repeat("0", 64) + "  agentbell_plan9_mips.tar.gz\n",
		} {
			b := newShBox(t, sums)
			old := []byte("the old agentbell")
			if err := os.MkdirAll(filepath.Dir(b.bin()), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(b.bin(), old, 0o755); err != nil {
				t.Fatal(err)
			}
			r := b.install(t)
			if r.code != 1 || !strings.Contains(r.stderr, "(E_CHECKSUM)") {
				t.Errorf("%s: exit %d, stderr %q; want exit 1 with E_CHECKSUM", name, r.code, r.stderr)
			}
			if got, _ := os.ReadFile(b.bin()); !bytes.Equal(got, old) {
				t.Errorf("%s: the existing agentbell changed", name)
			}
		}
	})

	t.Run("SPEC-Distribution-001-AC-11 the tools: no SHA-256 tool, only wget, no downloader, only openssl", func(t *testing.T) {
		base := []string{"sh", "uname", "mktemp", "rm", "mkdir", "tar", "gzip", "awk", "tr", "grep", "cat", "cp", "mv", "chmod", "sed", "basename", "dirname", "tail"}
		toolbox := func(t *testing.T, b *shBox, extra ...string) bool {
			dir := filepath.Join(filepath.Dir(b.fakes), "toolbox")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			for _, name := range append(slices.Clone(base), extra...) {
				target := filepath.Join(b.fakes, name)
				if _, err := os.Stat(target); err != nil {
					if target, err = exec.LookPath(name); err != nil {
						if slices.Contains(extra, name) {
							return false
						}
						t.Fatalf("this machine has no %s", name)
					}
				}
				if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
					t.Fatal(err)
				}
			}
			b.path = dir
			return true
		}
		for _, c := range []struct {
			name  string
			tools []string
			code  string // "": installs
		}{
			{"no SHA-256 tool", []string{"curl"}, "E_NO_SHA256_TOOL"},
			{"only wget", []string{"wget", "sha256sum"}, ""},
			{"neither curl nor wget", []string{"sha256sum"}, "E_NO_DOWNLOADER"},
			{"only openssl", []string{"curl", "openssl"}, ""},
		} {
			b := newShBox(t, "")
			if c.name == "only wget" || c.name == "neither curl nor wget" {
				// sha256sum is shasum on macOS.
				if _, err := exec.LookPath("sha256sum"); err != nil {
					c.tools = slices.Replace(c.tools, slices.Index(c.tools, "sha256sum"), slices.Index(c.tools, "sha256sum")+1, "shasum")
				}
			}
			if !toolbox(t, b, c.tools...) {
				t.Logf("%s: this machine lacks one of %v; skipped", c.name, c.tools)
				continue
			}
			r := b.install(t)
			_, installed := os.Stat(b.bin())
			switch {
			case c.code == "" && (r.code != 0 || installed != nil):
				t.Errorf("%s: exit %d, stderr %q; want it installed", c.name, r.code, r.stderr)
			case c.code != "" && (r.code != 1 || !strings.Contains(r.stderr, "("+c.code+")") || installed == nil):
				t.Errorf("%s: exit %d, stderr %q, installed %v; want exit 1 with %s and nothing installed", c.name, r.code, r.stderr, installed == nil, c.code)
			}
		}
	})

	t.Run("SPEC-Distribution-001-AC-12 an unsupported platform installs nothing", func(t *testing.T) {
		for _, c := range []struct{ s, m string }{{"FreeBSD", "amd64"}, {"Linux", "i686"}} {
			b := newShBox(t, "")
			b.vars = map[string]string{"FAKE_UNAME_S": c.s, "FAKE_UNAME_M": c.m}
			r := b.install(t)
			if r.code != 1 || !strings.Contains(r.stderr, "(E_UNSUPPORTED_PLATFORM)") ||
				!strings.Contains(r.stderr, "linux/amd64, linux/arm64, darwin/amd64, darwin/arm64, windows/amd64, windows/arm64") {
				t.Errorf("%s/%s: exit %d, stderr %q; want E_UNSUPPORTED_PLATFORM naming the 6 targets", c.s, c.m, r.code, r.stderr)
			}
			if left := emptyDir(b.home); left != "" {
				t.Errorf("%s/%s: the home folder now holds %s", c.s, c.m, left)
			}
		}
	})

	t.Run("SPEC-Distribution-001-AC-13 one marked PATH line in the shell's start-up file, once", func(t *testing.T) {
		for shell, file := range map[string]string{
			"/bin/bash":     ".bashrc",
			"/usr/bin/zsh":  ".zshrc",
			"/usr/bin/fish": ".config/fish/conf.d/agentbell.fish",
			"/bin/dash":     ".profile",
		} {
			b := newShBox(t, "")
			b.vars = map[string]string{"SHELL": shell}
			for range 2 {
				if r := b.install(t); r.code != 0 {
					t.Fatalf("%s: exit %d, stderr %q", shell, r.code, r.stderr)
				}
			}
			content, _ := os.ReadFile(filepath.Join(b.home, file))
			want := "export PATH=\"" + filepath.Dir(b.bin()) + ":$PATH\" # added by AgentBell installer\n"
			if strings.HasSuffix(file, ".fish") {
				want = "fish_add_path \"" + filepath.Dir(b.bin()) + "\" # added by AgentBell installer\n"
			}
			if string(content) != want {
				t.Errorf("%s: %s holds %q; want exactly %q", shell, file, content, want)
			}
		}

		// Already on PATH: nothing added.
		b := newShBox(t, "")
		b.vars = map[string]string{"SHELL": "/bin/bash"}
		b.path = filepath.Dir(b.bin()) + ":" + b.fakes + ":" + os.Getenv("PATH")
		if r := b.install(t); r.code != 0 || emptyFile(filepath.Join(b.home, ".bashrc")) != "" {
			t.Errorf("on PATH: exit %d, stderr %q, .bashrc %q; want nothing added", r.code, r.stderr, emptyFile(filepath.Join(b.home, ".bashrc")))
		}
		// --no-modify-path: nothing added, and the line is shown.
		b = newShBox(t, "")
		b.vars = map[string]string{"SHELL": "/bin/bash"}
		r := b.install(t, "--no-modify-path")
		if r.code != 0 || emptyFile(filepath.Join(b.home, ".bashrc")) != "" || !strings.Contains(r.stderr, `export PATH="`+filepath.Dir(b.bin())+`:$PATH"`) {
			t.Errorf("--no-modify-path: exit %d, stderr %q; want nothing added and the line shown", r.code, r.stderr)
		}
	})

	t.Run("SPEC-Distribution-001-AC-14 the setup offer reads the terminal, not stdin", func(t *testing.T) {
		for _, c := range []struct {
			name, answer string
			noSetup      bool
			setup        bool
		}{
			{"y", "y\n", false, true},
			{"n", "n\n", false, false},
			{"AGENTBELL_NO_SETUP=1", "", true, false},
		} {
			b := newShBox(t, "")
			b.vars = map[string]string{"AGENTBELL_NO_SETUP": ""}
			if c.noSetup {
				b.vars["AGENTBELL_NO_SETUP"] = "1"
			}
			r, asked, ok := installWithTerminal(t, b, c.answer)
			if !ok {
				t.Skip("needs a pseudo-terminal made by the test: Linux")
			}
			ranSetup := slices.Contains(recorded(t, b.record), "setup")
			if r.code != 0 || ranSetup != c.setup || asked == c.noSetup {
				t.Errorf("%s: exit %d, setup run %v, asked %v, stderr %q; want setup %v, asked %v", c.name, r.code, ranSetup, asked, r.stderr, c.setup, !c.noSetup)
			}
		}
		// No terminal at all: no question, and the command is shown.
		b := newShBox(t, "")
		b.vars = map[string]string{"AGENTBELL_NO_SETUP": ""}
		if r := b.install(t); r.code != 0 || !strings.Contains(r.stderr, "Run: agentbell setup") || slices.Contains(recorded(t, b.record), "setup") {
			t.Errorf("no terminal: exit %d, stderr %q; want Run: agentbell setup and no setup", r.code, r.stderr)
		}
	})

	t.Run("SPEC-Distribution-001-AC-15 --version, --bin-dir, and a running agentbell replaced by a rename", func(t *testing.T) {
		for name, v := range map[string][]string{"flag": {"--version", "v1.2.3"}, "variable": nil} {
			b := newShBox(t, "")
			if v == nil {
				b.vars = map[string]string{"AGENTBELL_VERSION": "v1.2.3"}
			}
			binDir := filepath.Join(filepath.Dir(b.home), "b")
			if r := b.install(t, append(v, "--bin-dir", binDir)...); r.code != 0 {
				t.Fatalf("%s: exit %d, stderr %q", name, r.code, r.stderr)
			}
			if got := b.g.paths(); !slices.Contains(got, "/releases/download/v1.2.3/agentbell_linux_amd64.tar.gz") {
				t.Errorf("%s: asked for %q; want /releases/download/v1.2.3/<asset>", name, got)
			}
			if _, err := os.Stat(filepath.Join(binDir, "agentbell")); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}

		b := newShBox(t, "")
		if r := b.install(t); r.code != 0 {
			t.Fatalf("exit %d, stderr %q", r.code, r.stderr)
		}
		before, _ := os.Stat(b.bin())
		running := exec.Command(b.bin(), helperSleep)
		if err := running.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = running.Process.Kill(); _ = running.Wait() }()
		if r := b.install(t); r.code != 0 {
			t.Fatalf("again, while agentbell runs: exit %d, stderr %q", r.code, r.stderr)
		}
		after, err := os.Stat(b.bin())
		if err != nil || os.SameFile(before, after) {
			t.Errorf("the running agentbell was not replaced by a new file (%v)", err)
		}
		if err := running.Process.Signal(syscall.Signal(0)); err != nil {
			t.Errorf("the old agentbell stopped running: %v", err)
		}
	})

	t.Run("SPEC-Distribution-001-AC-16 --uninstall removes the hooks, the program and only its PATH line", func(t *testing.T) {
		b := newShBox(t, "")
		b.vars = map[string]string{"SHELL": "/bin/bash"}
		bashrc := filepath.Join(b.home, ".bashrc")
		mine := "# my settings\nalias ll='ls -l'\nexport EDITOR=vi\n"
		if err := os.WriteFile(bashrc, []byte(mine), 0o644); err != nil {
			t.Fatal(err)
		}
		if r := b.install(t); r.code != 0 {
			t.Fatalf("install: exit %d, stderr %q", r.code, r.stderr)
		}
		if content, _ := os.ReadFile(bashrc); !strings.Contains(string(content), "# added by AgentBell installer") {
			t.Fatalf(".bashrc after install: %q; want the marked line", content)
		}
		r := b.install(t, "--uninstall")
		if r.code != 0 || r.stdout != "AgentBell removed from "+filepath.Dir(b.bin())+"\n" {
			t.Errorf("--uninstall: exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
		}
		if !slices.Contains(recorded(t, b.record), "uninstall --all --purge --yes") {
			t.Errorf("agentbell was asked %q; want uninstall --all --purge --yes", recorded(t, b.record))
		}
		if _, err := os.Stat(b.bin()); err == nil {
			t.Error("the program is still there")
		}
		if content, _ := os.ReadFile(bashrc); string(content) != mine {
			t.Errorf(".bashrc after --uninstall: %q; want %q", content, mine)
		}
	})
}

// emptyFile is the content of path, "" when there is none.
func emptyFile(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

// emptyDir reports what dir holds, "" when it is empty or gone.
func emptyDir(dir string) string {
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return strings.Join(names, ", ")
}

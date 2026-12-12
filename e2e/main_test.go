// SPDX-License-Identifier: MIT

// Package e2e runs the built agentbell binary as a child process, the way users and agents run it.
package e2e

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/platform"
)

// skipInWSL skips a test of the Linux players and notifiers when it runs in WSL, where AgentBell
// uses the Windows host's (SPEC-Alert-001 D8). CI runs it on plain Linux.
func skipInWSL(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "linux" && platform.IsWSL(os.ReadFile, os.Getenv) {
		t.Skip("WSL alerts through the Windows host: this test of the Linux players runs on plain Linux")
	}
}

// How long a build, and one run of agentbell, may take before the test gives up on it.
const (
	buildTimeout = 5 * time.Minute
	runTimeout   = 30 * time.Second
)

// agentbell is the binary built once by TestMain, without injected build information.
var agentbell string

// prebuiltVar names a variable that holds the path of an agentbell binary to test instead of
// building one: for a machine that can run the tests but has no Go toolchain (the test binary and
// agentbell are then both cross-compiled elsewhere). Tests that need to build are skipped.
const prebuiltVar = "AGENTBELL_E2E_BIN"

// The test binary also plays the version command of a fake Agent: one that answers, and one that
// never does.
const (
	helperVersion = "e2e-agent-version"
	helperHang    = "e2e-agent-hangs"
)

func TestMain(m *testing.M) {
	fakeAgentbell()          // the agentbell the installers download
	sleepHelper(os.Args[1:]) // a program that keeps running
	runHelper(os.Args[1:])   // the Wrapper's command
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case helperVersion:
			fmt.Println("fake-agent 4.5.6")
			fmt.Println("a second line that nobody wants")
			_ = os.Stdout.Close() // not left to the exit: a -race binary sleeps before it exits
			os.Exit(0)
		case helperHang:
			time.Sleep(2 * runTimeout)
			os.Exit(0)
		}
	}
	dir, err := os.MkdirTemp("", "agentbell-e2e-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if agentbell = os.Getenv(prebuiltVar); agentbell == "" {
		agentbell, err = build(context.Background(), dir, "")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	// The first run of a new program can take hundreds of milliseconds while security software
	// scans it. That is not AgentBell's time, so it is spent here and not in a timed test.
	warm, cancel := context.WithTimeout(context.Background(), runTimeout)
	first := exec.CommandContext(warm, agentbell, "version")
	first.Env = isolatedEnv(dir) // like every run of a test: never the real user's folders
	_ = first.Run()
	cancel()
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// build compiles cmd/agentbell into dir the way releases do (CGO_ENABLED=0), with optional -ldflags
// and build tags. -buildvcs=false keeps the version out of git: in a checkout of a release tag, Go
// would stamp the tag as the module version, and a build without -X would report it instead of dev.
func build(ctx context.Context, dir, ldflags string, tags ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, buildTimeout)
	defer cancel()
	out := filepath.Join(dir, "agentbell")
	if runtime.GOOS == "windows" {
		out += ".exe"
	}
	args := []string{"build", "-buildvcs=false", "-o", out}
	if ldflags != "" {
		args = append(args, "-ldflags", ldflags)
	}
	if len(tags) > 0 {
		args = append(args, "-tags", strings.Join(tags, ","))
	}
	args = append(args, "github.com/astro05/AgentBell/cmd/agentbell")
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("go build: %w\n%s", errors.Join(err, ctx.Err()), b)
	}
	return out, nil
}

type result struct {
	stdout, stderr string
	code           int
}

// run runs bin with args in a fresh home folder, so no real user configuration is read or written.
func run(t *testing.T, bin string, args ...string) result {
	t.Helper()
	return runIn(t, isolatedEnv(t.TempDir()), bin, args...)
}

// runIn runs bin with args and exactly the environment environ.
func runIn(t *testing.T, environ []string, bin string, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = environ
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if ctx.Err() != nil || !errors.As(err, &exit) {
			t.Fatalf("agentbell %s: %v", strings.Join(args, " "), errors.Join(err, ctx.Err()))
		}
		code = exit.ExitCode()
	}
	return result{stdout.String(), stderr.String(), code}
}

// with returns environ with the variables of set replacing or joining it.
func with(environ []string, set map[string]string) []string {
	var out []string
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv[1:], "=")
		if _, replaced := set[kv[:1]+name]; !replaced {
			out = append(out, kv)
		}
	}
	for name, value := range set {
		out = append(out, name+"="+value)
	}
	return out
}

// isolatedEnv is this process's environment with every folder AgentBell reads pointed into home,
// and AgentBell's own variables removed.
// terminalVars are the variables of SPEC-Alert-001's Terminal apps table. The terminal the tests
// run in sets some of them; a test that wants a terminal app sets its own.
var terminalVars = map[string]bool{
	"TERM_PROGRAM": true, "TMUX": true, "TERMINAL_EMULATOR": true, "KITTY_WINDOW_ID": true,
	"ALACRITTY_WINDOW_ID": true, "KONSOLE_VERSION": true, "WT_SESSION": true,
}

func isolatedEnv(home string) []string {
	overrides := map[string]string{
		"HOME":            home,
		"USERPROFILE":     home,
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"XDG_STATE_HOME":  filepath.Join(home, ".local", "state"),
		"XDG_CACHE_HOME":  filepath.Join(home, ".cache"),
		"APPDATA":         filepath.Join(home, "AppData", "Roaming"),
		"LOCALAPPDATA":    filepath.Join(home, "AppData", "Local"),
	}
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv[1:], "=") // kv[1:]: Windows has entries like "=C:=C:\x"
		name = kv[:1] + name
		if _, ok := overrides[strings.ToUpper(name)]; ok || strings.HasPrefix(strings.ToUpper(name), "AGENTBELL_") || terminalVars[strings.ToUpper(name)] {
			continue
		}
		env = append(env, kv)
	}
	for name, value := range overrides {
		env = append(env, name+"="+value)
	}
	return env
}

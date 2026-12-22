// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"io"
	"os"
	"os/exec"

	"github.com/astro05/AgentBell/internal/platform"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// NewSystem returns the System of this machine: its files, its PATH and its environment. version
// runs an Agent's version command (System.Version); cmd/agentbell passes one that is bounded.
func NewSystem(goos, home string, getenv func(string) string, version func(ctx context.Context, argv []string) string) System {
	return System{
		GOOS:     goos,
		Home:     home,
		Getenv:   getenv,
		LookPath: exec.LookPath,
		ReadFile: readFile,
		Stat:     os.Stat,
		ReadDir:  os.ReadDir,
		Version:  version,
		// Only for the home of the user running AgentBell: a test's HOME has no Documents of
		// Windows' own.
		Documents: func() string { return platform.Documents(home) },
	}
}

// readFile reads a file, unless it is bigger than any settings file should be (A3).
func readFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close() //nolint:errcheck // only read from
	b, err := io.ReadAll(io.LimitReader(f, edit.MaxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(b) > edit.MaxFileSize {
		return nil, ErrTooLarge
	}
	return b, nil
}

// The name a shell-line Hook calls AgentBell by.
const program = "agentbell"

// NewHookCommand works out how Hooks call AgentBell (D6). running is the path of this program.
// When the agentbell on PATH is the same file, that path is used: it is the one that stays when
// the program is upgraded (/opt/homebrew/bin/agentbell, not the versioned folder it links to).
// Everywhere but on Windows a shell-line Hook names the program by that path (D29): an app
// started from the Dock or a launcher has no PATH that leads to it. Windows' apps run a line
// through shells that read a quoted path differently, and get the user's Path.
func NewHookCommand(goos, running string, lookPath func(string) (string, error), sameFile func(a, b string) bool) HookCommand {
	cmd := HookCommand{Exe: running, ByPath: goos != "windows"}
	if onPath, err := lookPath(program); err == nil && sameFile(onPath, running) {
		cmd.Exe = onPath
	}
	return cmd
}

// SameFile reports whether two paths lead to one file, through links too.
func SameFile(a, b string) bool {
	one, err := os.Stat(a)
	if err != nil {
		return false
	}
	other, err := os.Stat(b)
	return err == nil && os.SameFile(one, other)
}

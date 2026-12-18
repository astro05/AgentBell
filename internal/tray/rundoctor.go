// SPDX-License-Identifier: MIT

package tray

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
)

// doctorOS is what Run doctor uses of the machine; tests give their own (AC-19).
type doctorOS struct {
	start    func(argv []string) error         // starts a program detached
	lookPath func(name string) (string, error) // finds a program on PATH
	report   func(exe string) ([]byte, error)  // the doctor report, for doctor.txt
}

// osDoctor is this machine's.
var osDoctor = doctorOS{
	start:    func(argv []string) error { return platform.StartDetached(argv, nil) },
	lookPath: exec.LookPath,
	report: func(exe string) ([]byte, error) {
		var out strings.Builder
		ctx, cancel := context.WithTimeout(context.Background(), 30e9)
		defer cancel()
		_, err := platform.RunBounded(ctx, []string{exe, "doctor", "--no-color"}, platform.RunOptions{Stdout: &out})
		return []byte(out.String()), err
	},
}

// linuxTerminals are the terminals Run doctor tries on Linux, in order, with the words that come
// before the command (D11).
var linuxTerminals = [][]string{
	{"x-terminal-emulator", "-e"},
	{"gnome-terminal", "--"},
	{"konsole", "-e"},
	{"xfce4-terminal", "-x"},
	{"kitty"},
	{"wezterm", "start", "--"},
	{"alacritty", "-e"},
	{"xterm", "-e"},
}

// runDoctor opens a terminal running `agentbell doctor --pause` (D11).
func runDoctor(env cli.Env, goos, exe string, sys doctorOS) error {
	if ok, err := inTerminal(env, goos, exe, "doctor", sys); ok || err != nil {
		return err
	}
	// No terminal: the report goes to a file, opened with the user's viewer (EC-20).
	dir := dirOf(env.Dirs)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	text, _ := sys.report(exe)
	file := filepath.Join(dir, "doctor.txt")
	if err := os.WriteFile(file, text, 0o600); err != nil {
		return err
	}
	opener, err := sys.lookPath("xdg-open")
	if err == nil {
		err = sys.start([]string{opener, file})
	}
	if err != nil {
		return errors.New("the doctor's report is in " + file)
	}
	return nil
}

// runUpdate opens a terminal running `agentbell update --pause` (D18): it asks before it
// updates, and starts the Tray again from the new program.
func runUpdate(env cli.Env, goos, exe string, sys doctorOS) error {
	if ok, err := inTerminal(env, goos, exe, "update", sys); ok || err != nil {
		return err
	}
	return errors.New("no terminal found: run agentbell update in one")
}

// inTerminal opens a terminal window running `<exe> <command> --pause`, by OS (D11): Windows
// cmd.exe's start, macOS a <command>.command file opened with open, Linux the first terminal of
// linuxTerminals found. It reports false, with no error, on Linux with no terminal.
func inTerminal(env cli.Env, goos, exe, command string, sys doctorOS) (bool, error) {
	switch goos {
	case "windows":
		return true, sys.start([]string{"cmd.exe", "/c", "start", "AgentBell " + command, exe, command, "--pause"})
	case "darwin":
		dir := dirOf(env.Dirs)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return true, err
		}
		script := filepath.Join(dir, command+".command")
		content := "#!/bin/sh\nexec " + shellQuote(exe) + " " + command + " --pause\n"
		if err := os.WriteFile(script, []byte(content), 0o700); err != nil {
			return true, err
		}
		if err := os.Chmod(script, 0o700); err != nil {
			return true, err
		}
		return true, sys.start([]string{"open", script})
	}
	for _, term := range linuxTerminals {
		path, err := sys.lookPath(term[0])
		if err != nil {
			continue
		}
		argv := append([]string{path}, term[1:]...)
		return true, sys.start(append(argv, exe, command, "--pause"))
	}
	return false, nil
}

// runBounded runs argv with no window, at most 60 s, and gives what it printed.
func runBounded(ctx context.Context, argv []string) ([]byte, error) {
	var out strings.Builder
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	_, err := platform.RunBounded(ctx, argv, platform.RunOptions{Stdout: &out})
	return []byte(out.String()), err
}

// shellQuote is s in single quotes, for the one line of doctor.command.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

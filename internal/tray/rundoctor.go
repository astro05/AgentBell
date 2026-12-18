// SPDX-License-Identifier: MIT

package tray

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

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
	dir := dirOf(env.Dirs)
	switch goos {
	case "windows":
		return sys.start([]string{"cmd.exe", "/c", "start", "AgentBell doctor", exe, "doctor", "--pause"})
	case "darwin":
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		script := filepath.Join(dir, "doctor.command")
		content := "#!/bin/sh\nexec " + shellQuote(exe) + " doctor --pause\n"
		if err := os.WriteFile(script, []byte(content), 0o700); err != nil {
			return err
		}
		if err := os.Chmod(script, 0o700); err != nil {
			return err
		}
		return sys.start([]string{"open", script})
	}
	for _, term := range linuxTerminals {
		path, err := sys.lookPath(term[0])
		if err != nil {
			continue
		}
		argv := append([]string{path}, term[1:]...)
		return sys.start(append(argv, exe, "doctor", "--pause"))
	}
	// No terminal: the report goes to a file, opened with the user's viewer (EC-20).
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

// shellQuote is s in single quotes, for the one line of doctor.command.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

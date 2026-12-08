// SPDX-License-Identifier: MIT

package e2e

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// hookCommand builds the process that runs the command line `<bin> <args>` the way shell does: one
// of hookShells. bin and args hold no quote characters. ok is false when the shell isn't on this
// machine.
func hookCommand(ctx context.Context, shell, bin string, args ...string) (cmd *exec.Cmd, ok bool) {
	line := strings.Join(args, " ")
	switch shell {
	case "argv":
		return exec.CommandContext(ctx, bin, args...), true
	case "cmd /C":
		// cmd.exe has quoting rules of its own, so it gets its command line as it is: with /S,
		// what stands between the outer quotes is the command.
		cmd = exec.CommandContext(ctx, "cmd.exe")
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `cmd.exe /S /C ""` + bin + `" ` + line + `"`}
		return cmd, true
	case "PowerShell 5.1", "pwsh":
		program := "powershell.exe"
		if shell == "pwsh" {
			program = "pwsh.exe"
		}
		path, err := exec.LookPath(program)
		if err != nil {
			return nil, false
		}
		return exec.CommandContext(ctx, path, "-NoProfile", "-NonInteractive", "-Command", "& '"+bin+"' "+line), true
	case "Git Bash":
		bash := gitBash()
		if bash == "" {
			return nil, false
		}
		return exec.CommandContext(ctx, bash, "-c", "'"+filepath.ToSlash(bin)+"' "+line), true
	}
	return nil, false
}

// gitBash finds the bash.exe of Git for Windows; "" when there is none. A plain search of PATH
// could find WSL's bash.exe, which runs Linux programs.
func gitBash() string {
	candidates := []string{filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "bash.exe")}
	if git, err := exec.LookPath("git.exe"); err == nil {
		// <Git>\cmd\git.exe or <Git>\bin\git.exe
		candidates = append(candidates, filepath.Join(filepath.Dir(filepath.Dir(git)), "bin", "bash.exe"))
	}
	for _, bash := range candidates {
		if info, err := os.Stat(bash); err == nil && !info.IsDir() {
			return bash
		}
	}
	return ""
}

// SPDX-License-Identifier: MIT

package e2e

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

// endByInterrupt ends this process with the exit code Windows gives a console program that Ctrl+C
// or Ctrl+Break ended.
func endByInterrupt() { os.Exit(0xC000013A) }

// interruptWrapped runs the test build with args in a console process group of its own, presses
// Ctrl+Break in it once <marks>/started is there, and returns the exit code.
func interruptWrapped(t *testing.T, m machine, marks string, args ...string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, fakebell(t), args...)
	cmd.Env = m.environ
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	var output strings.Builder
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, marks, "started")
	// Ctrl+C can't be sent to a process group of its own; Ctrl+Break is, and AgentBell and Go
	// programs take both as an interrupt.
	if err := windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(cmd.Process.Pid)); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if os.Getenv("CI") == "" {
			t.Skipf("no console to send Ctrl+Break in: %v", err)
		}
		t.Fatalf("GenerateConsoleCtrlEvent: %v", err)
	}
	err := cmd.Wait()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0
	case ctx.Err() != nil || !errors.As(err, &exit):
		t.Fatalf("agentbell %s: %v\n%s", strings.Join(args, " "), errors.Join(err, ctx.Err()), output.String())
	}
	return exit.ExitCode()
}

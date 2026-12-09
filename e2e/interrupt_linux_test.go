// SPDX-License-Identifier: MIT

package e2e

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

// interruptWrapped runs the test build with args as the leader of a new session whose controlling
// terminal is a new pseudo-terminal, types Ctrl+C at it once <marks>/started is there, and returns
// the exit code. The terminal sends SIGINT to its foreground process group: the Wrapper and its
// command, as at a shell.
func interruptWrapped(t *testing.T, m machine, marks string, args ...string) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), runTimeout)
	defer cancel()
	master, slave := openPty(t)
	defer master.Close()
	go func() { _, _ = io.Copy(io.Discard, master) }()
	cmd := exec.CommandContext(ctx, fakebell(t), args...)
	cmd.Env = m.environ
	var output strings.Builder
	cmd.Stdout, cmd.Stderr = &output, &output
	cmd.ExtraFiles = []*os.File{slave} // file descriptor 3
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 3}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = slave.Close()
	waitFor(t, marks, "started")
	if _, err := master.Write([]byte{0x03}); err != nil {
		t.Fatal(err)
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

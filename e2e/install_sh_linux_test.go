// SPDX-License-Identifier: MIT

package e2e

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// installWithTerminal runs install.sh in a session whose terminal is a pseudo-terminal made by
// the test, with stdin a pipe, as in `curl … | sh`; answer is typed on the terminal. asked tells
// whether the setup question appeared on the terminal.
func installWithTerminal(t *testing.T, b *shBox, answer string) (r result, asked, ok bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), runTimeout)
	defer cancel()
	master, slave := openPty(t)
	script, err := filepath.Abs(filepath.Join("..", "install", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "sh", script)
	cmd.Env = b.environ()
	cmd.Stdin = strings.NewReader("") // a pipe, not the terminal
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.ExtraFiles = []*os.File{slave} // file descriptor 3
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 3}
	var screen bytes.Buffer
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(&screen, master) // ends with EIO once the session is gone
		close(done)
	}()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = slave.Close()
	if answer != "" {
		_, _ = master.Write([]byte(answer))
	}
	err = cmd.Wait()
	_ = master.Close()
	<-done
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if ctx.Err() != nil || !errors.As(err, &exit) {
			t.Fatalf("install.sh with a terminal: %v", errors.Join(err, ctx.Err()))
		}
		code = exit.ExitCode()
	}
	return result{code: code, stdout: stdout.String(), stderr: stderr.String()},
		strings.Contains(screen.String(), "Set up AgentBell for your agents now?"), true
}

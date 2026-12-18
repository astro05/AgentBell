// SPDX-License-Identifier: MIT

package e2e

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

// hasPty says whether the tests can make a pseudo-terminal here.
var hasPty = true

// answerAtTerminal runs bin at a new pseudo-terminal, the way a person runs it in a shell, waits
// until it has shown prompt, types answer, and returns the exit code and everything the terminal
// showed, without colour codes: a pseudo-terminal shows colour, and the callers look at the text.
func answerAtTerminal(t *testing.T, environ []string, bin, prompt, answer string, args ...string) (code int, shown string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), runTimeout)
	defer cancel()
	master, slave := openPty(t)
	defer master.Close()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = environ
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	// A session of its own with the pseudo-terminal as its terminal: Ctrl+C typed there reaches
	// this program and nothing else.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		_ = slave.Close()
		t.Fatalf("agentbell %s: %v", strings.Join(args, " "), err)
	}
	_ = slave.Close()

	var all bytes.Buffer
	asked := make(chan struct{})
	read := make(chan struct{})
	go func() {
		defer close(read)
		buf := make([]byte, 4096)
		typed := false
		for {
			n, err := master.Read(buf) // ends with an error once the program has gone
			all.Write(buf[:n])
			if !typed && strings.Contains(sgr.ReplaceAllString(all.String(), ""), prompt) {
				typed = true
				close(asked)
			}
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-asked:
		if _, err := master.WriteString(answer); err != nil {
			t.Errorf("typing the answer: %v", err)
		}
	case <-read:
		// It ended without asking: the caller sees that in what was shown.
	case <-ctx.Done():
		t.Errorf("agentbell %s never showed %q", strings.Join(args, " "), prompt)
	}
	err := cmd.Wait()
	select {
	case <-read:
	case <-time.After(5 * time.Second):
		t.Error("the pseudo-terminal's output didn't end")
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case ctx.Err() == nil && errors.As(err, &exit):
		code = exit.ExitCode()
	default:
		t.Fatalf("agentbell %s: %v", strings.Join(args, " "), errors.Join(err, ctx.Err()))
	}
	return code, sgr.ReplaceAllString(all.String(), "")
}

// sgr matches a colour or style code.
var sgr = regexp.MustCompile(`\x1b\[[0-9;]*m`)

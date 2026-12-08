// SPDX-License-Identifier: MIT

package e2e

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// runInSession runs agentbell as the leader of a new session, with its stdout and stderr
// captured. With terminal, a new pseudo-terminal is the session's controlling terminal, the way
// a shell's terminal is, and what agentbell wrote to it is returned; without, the session has no
// terminal at all (an editor's agent, a service).
func runInSession(t *testing.T, environ []string, terminal bool, args ...string) (result, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, agentbell, args...)
	cmd.Env = environ
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

	var master, slave *os.File
	shown := make(chan []byte, 1)
	if terminal {
		master, slave = openPty(t)
		defer master.Close()
		cmd.ExtraFiles = []*os.File{slave} // file descriptor 3 of agentbell
		cmd.SysProcAttr.Setctty, cmd.SysProcAttr.Ctty = true, 3
		go func() {
			// Ends with an error once every slave side is closed; what was written comes first.
			b, _ := io.ReadAll(master)
			shown <- b
		}()
	}

	code := 0
	err := cmd.Run()
	if slave != nil {
		_ = slave.Close()
	}
	if err != nil {
		var exit *exec.ExitError
		if ctx.Err() != nil || !errors.As(err, &exit) {
			t.Fatalf("agentbell %s: %v", strings.Join(args, " "), errors.Join(err, ctx.Err()))
		}
		code = exit.ExitCode()
	}
	r := result{stdout.String(), stderr.String(), code}
	if !terminal {
		return r, nil
	}
	select {
	case b := <-shown:
		return r, b
	case <-time.After(5 * time.Second):
		t.Fatal("the pseudo-terminal's output didn't end")
		return r, nil
	}
}

// openPty makes a new pseudo-terminal: what libc's posix_openpt, unlockpt and ptsname do.
func openPty(t *testing.T) (master, slave *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("open /dev/ptmx: %v", err)
	}
	fd := int(master.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatalf("unlock the pseudo-terminal: %v", err)
	}
	n, err := unix.IoctlGetUint32(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatalf("number of the pseudo-terminal: %v", err)
	}
	slave, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("open the pseudo-terminal: %v", err)
	}
	return master, slave
}

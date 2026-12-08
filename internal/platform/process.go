// SPDX-License-Identifier: MIT

package platform

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"time"
)

// The codes of the process helpers (SPEC-001 §4.2).
const (
	CodeProcessStart = "E_PROCESS_START" // the program couldn't be started
	CodeDeadline     = "E_DEADLINE"      // the context ended before the program exited
)

// Error is a failure with one of this package's stable codes, for the caller to act on and log.
type Error struct {
	Code string
	Err  error
}

func (e *Error) Error() string { return e.Err.Error() + " (" + e.Code + ")" }

func (e *Error) Unwrap() error { return e.Err }

// RunOptions are the streams and environment of a program run by RunBounded.
type RunOptions struct {
	Env            []string  // nil = inherit the caller's environment
	Stdin          io.Reader // nil = no input
	Stdout, Stderr io.Writer // nil = discarded
}

// RunBounded runs argv in its own process group (a Job object on Windows) and waits for it. When
// ctx ends first, the whole process tree is killed and the error carries CodeDeadline. A program
// that can't be started gives CodeProcessStart. A non-zero exit is not an error.
//
// It is for programs that are done when they exit: on Windows, anything the program left running
// is ended when RunBounded returns.
func RunBounded(ctx context.Context, argv []string, opts RunOptions) (exitCode int, err error) {
	if len(argv) == 0 {
		return -1, &Error{Code: CodeProcessStart, Err: errors.New("no program given")}
	}
	if err := ctx.Err(); err != nil {
		return -1, &Error{Code: CodeDeadline, Err: err}
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = opts.Env, opts.Stdin, opts.Stdout, opts.Stderr
	cmd.WaitDelay = killGrace // don't wait for a stream that an escaped process still holds open
	tree, err := startTree(cmd)
	if err != nil {
		return -1, &Error{Code: CodeProcessStart, Err: err}
	}
	defer tree.release()

	exited := make(chan struct{})
	go func() {
		// Wait's error repeats a non-zero exit code, or says a stream outlived the process;
		// the exit code below is all the caller is told.
		_ = cmd.Wait()
		close(exited)
	}()
	select {
	case <-exited:
		return cmd.ProcessState.ExitCode(), nil
	case <-ctx.Done():
		tree.kill()
		<-exited
		return -1, &Error{Code: CodeDeadline, Err: context.Cause(ctx)}
	}
}

// killGrace is how long RunBounded waits for a killed tree to let go of its streams.
const killGrace = 500 * time.Millisecond

// StartDetached starts argv as a process that outlives the caller: in a session (Windows: a
// process group) of its own, without a console window, and with none of the caller's streams.
// It returns once the process has started. env nil means the caller's environment.
func StartDetached(argv []string, env []string) error {
	if len(argv) == 0 {
		return &Error{Code: CodeProcessStart, Err: errors.New("no program given")}
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = env // stdin, stdout and stderr stay nil: the null device
	cmd.SysProcAttr = detached()
	if err := cmd.Start(); err != nil {
		return &Error{Code: CodeProcessStart, Err: err}
	}
	// Nobody waits for it: it belongs to no one once the caller has exited.
	_ = cmd.Process.Release()
	return nil
}

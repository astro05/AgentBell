// SPDX-License-Identifier: MIT

//go:build !windows

package platform

import (
	"os"
	"syscall"
)

// ExitOf is the exit code a shell gives for a program that ended as state says (128 plus the
// signal's number for one a signal ended), and whether Ctrl+C (SIGINT) ended it.
func ExitOf(state *os.ProcessState) (code int, interrupted bool) {
	if ws, ok := state.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal()), ws.Signal() == syscall.SIGINT
	}
	return state.ExitCode(), false
}

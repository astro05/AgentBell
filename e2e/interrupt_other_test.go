// SPDX-License-Identifier: MIT

//go:build !windows

package e2e

import (
	"os"
	"os/signal"
	"syscall"
	"time"
)

// endByInterrupt ends this process the way Ctrl+C ends a program that doesn't handle it: by
// SIGINT.
func endByInterrupt() {
	signal.Reset(os.Interrupt)
	_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
	time.Sleep(time.Second)
	os.Exit(1)
}

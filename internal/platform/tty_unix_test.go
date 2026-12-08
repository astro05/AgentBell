// SPDX-License-Identifier: MIT

//go:build !windows

package platform_test

import (
	"os"
	"syscall"
	"testing"
)

// openTerminal opens the master side of a new pseudo-terminal, which is a terminal device like
// the one a person's shell runs in, and uses it for both streams. CI runners have no terminal of
// their own.
func openTerminal(t *testing.T) (stdin, stdout *os.File) {
	t.Helper()
	f, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("open /dev/ptmx: %v", err)
	}
	t.Cleanup(func() { f.Close() })
	return f, f
}

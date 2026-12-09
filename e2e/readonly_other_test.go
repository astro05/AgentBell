// SPDX-License-Identifier: MIT

//go:build !windows

package e2e

import (
	"os"
	"testing"
)

// readOnly takes away the right to make files in dir, until the test ends.
func readOnly(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) // so the test's folder can be removed
}

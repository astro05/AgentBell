// SPDX-License-Identifier: MIT

//go:build !windows

package update_test

import (
	"os"
	"testing"
)

// readOnly takes away the right to make files in dir, until the test ends. Root may write to
// any folder, so the test skips when it runs as root (a WSL shell's default user, for one).
func readOnly(t *testing.T, dir string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root can write to a read-only folder")
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) // so the test's folder can be removed
}

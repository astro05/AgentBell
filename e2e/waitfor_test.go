// SPDX-License-Identifier: MIT

//go:build linux || windows

package e2e

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// waitFor waits until dir/name is there.
func waitFor(t *testing.T, dir, name string) {
	t.Helper()
	for range 500 { // at most 10 s
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s never appeared", name)
}

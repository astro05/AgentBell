// SPDX-License-Identifier: MIT

//go:build !windows

package tray

import "testing"

// readRunValue is not reached: only Windows has a Run key.
func readRunValue(t *testing.T, _ string) string {
	t.Helper()
	t.Fatal("no Run key on this OS")
	return ""
}

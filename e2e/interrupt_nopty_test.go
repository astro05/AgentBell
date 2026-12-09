// SPDX-License-Identifier: MIT

//go:build !linux && !windows

package e2e

import "testing"

// interruptWrapped needs a pseudo-terminal made by the test, which only the Linux tests have.
func interruptWrapped(t *testing.T, _ machine, _ string, _ ...string) int {
	t.Helper()
	t.Skip("needs a pseudo-terminal made by the test: Linux, or a console on Windows")
	return 0
}

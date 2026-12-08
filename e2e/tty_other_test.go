// SPDX-License-Identifier: MIT

//go:build !linux

package e2e

import "testing"

// runInSession needs a pseudo-terminal made by the test, which only the Linux tests have.
func runInSession(t *testing.T, _ []string, _ bool, _ ...string) (result, []byte) {
	t.Helper()
	t.Skip("needs a pseudo-terminal made by the test: Linux")
	return result{}, nil
}

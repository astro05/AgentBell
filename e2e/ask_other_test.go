// SPDX-License-Identifier: MIT

//go:build !linux

package e2e

import "testing"

// hasPty says whether the tests can make a pseudo-terminal here: only the Linux tests can.
var hasPty = false

// answerAtTerminal is for the Linux tests; a test asks hasPty first.
func answerAtTerminal(t *testing.T, _ []string, _, _, _ string, _ ...string) (code int, shown string) {
	t.Helper()
	t.Error("answerAtTerminal needs a pseudo-terminal made by the test: Linux")
	return 0, ""
}

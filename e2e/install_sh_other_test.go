// SPDX-License-Identifier: MIT

//go:build !windows && !linux

package e2e

import "testing"

// installWithTerminal needs a pseudo-terminal made by the test, which only the Linux tests make.
func installWithTerminal(*testing.T, *shBox, string) (r result, asked, ok bool) {
	return result{}, false, false
}

// SPDX-License-Identifier: MIT

//go:build !windows && !linux && !darwin

package platform_test

import (
	"os"
	"testing"
)

// openTerminal skips the test: AgentBell is not built for this OS, and each OS makes a
// pseudo-terminal its own way.
func openTerminal(t *testing.T) (stdin, stdout *os.File) {
	t.Helper()
	t.Skip("no pseudo-terminal fixture for this OS")
	return nil, nil
}

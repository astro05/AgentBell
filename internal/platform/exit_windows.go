// SPDX-License-Identifier: MIT

package platform

import "os"

// statusControlCExit is the exit code of a console program that Ctrl+C or Ctrl+Break ended.
const statusControlCExit = 0xC000013A

// ExitOf is the exit code of a program that ended as state says, and whether Ctrl+C (or
// Ctrl+Break) ended it.
func ExitOf(state *os.ProcessState) (code int, interrupted bool) {
	code = state.ExitCode()
	return code, uint32(code) == statusControlCExit
}

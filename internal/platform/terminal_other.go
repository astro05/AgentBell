// SPDX-License-Identifier: MIT

//go:build !windows

package platform

import "os"

// isMSYSPty is only meaningful on Windows, where MSYS2 and Cygwin terminals use named pipes.
func isMSYSPty(*os.File) bool { return false }

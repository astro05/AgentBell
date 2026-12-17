// SPDX-License-Identifier: MIT

//go:build !windows

package platform

import "os"

// enableEscapes lets out, a terminal, act on escape sequences: Unix terminals always do.
func enableEscapes(*os.File) (undo func(), ok bool) { return func() {}, true }

// isMSYSPty is only meaningful on Windows, where MSYS2 and Cygwin terminals use named pipes.
func isMSYSPty(*os.File) bool { return false }

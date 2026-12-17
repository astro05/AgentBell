// SPDX-License-Identifier: MIT

package platform

import (
	"encoding/binary"
	"os"
	"path"
	"strings"

	"golang.org/x/sys/windows"
)

// enableEscapes lets out, a console, act on escape sequences (cursor movement, clearing a line),
// which a console started the old way doesn't, and returns what puts its mode back. ok is false
// when out acts on none: not a console, or one that refuses the mode (SPEC-001 EC-24).
func enableEscapes(out *os.File) (undo func(), ok bool) {
	h := windows.Handle(out.Fd())
	var mode uint32
	switch {
	case windows.GetConsoleMode(h, &mode) != nil:
		return func() {}, false
	case mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING != 0:
		return func() {}, true
	case windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) != nil:
		return func() {}, false
	}
	return func() { _ = windows.SetConsoleMode(h, mode) }, true
}

// isMSYSPty reports whether f is one of the named pipes MSYS2 and Cygwin terminals (mintty, as in
// Git Bash) use in place of a console, such as \msys-1888ae32e00d56aa-pty0-from-master.
func isMSYSPty(f *os.File) bool {
	h := windows.Handle(f.Fd())
	if kind, err := windows.GetFileType(h); err != nil || kind != windows.FILE_TYPE_PIPE {
		return false
	}
	// FILE_NAME_INFO: the name's length in bytes (uint32), then the name in UTF-16.
	buf := make([]byte, 4+2*windows.MAX_PATH)
	if err := windows.GetFileInformationByHandleEx(h, windows.FileNameInfo, &buf[0], uint32(len(buf))); err != nil {
		return false
	}
	size := int(binary.LittleEndian.Uint32(buf))
	if size > len(buf)-4 {
		return false
	}
	name := make([]uint16, size/2)
	for i := range name {
		name[i] = binary.LittleEndian.Uint16(buf[4+2*i:])
	}
	full := windows.UTF16ToString(name)
	base := full[strings.LastIndexByte(full, '\\')+1:]
	for _, pattern := range []string{"msys-*-pty*", "cygwin-*-pty*"} {
		if ok, _ := path.Match(pattern, base); ok {
			return true
		}
	}
	return false
}

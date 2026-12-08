// SPDX-License-Identifier: MIT

package platform_test

import (
	"os"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

// openTerminal makes a new pseudo-terminal and returns its slave side for both streams: the
// device a person's shell runs on. (On macOS the master side is not a terminal.) CI runners have
// no terminal of their own.
func openTerminal(t *testing.T) (stdin, stdout *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("open /dev/ptmx: %v", err)
	}
	t.Cleanup(func() { master.Close() }) // after the slave: closing the master hangs it up
	fd := int(master.Fd())

	// What libc's grantpt, unlockpt and ptsname do.
	if err := unix.IoctlSetInt(fd, unix.TIOCPTYGRANT, 0); err != nil {
		t.Fatalf("grant the pseudo-terminal: %v", err)
	}
	if err := unix.IoctlSetInt(fd, unix.TIOCPTYUNLK, 0); err != nil {
		t.Fatalf("unlock the pseudo-terminal: %v", err)
	}
	// TIOCPTYGNAME writes the slave's path into 128 bytes. x/sys/unix has no ioctl wrapper that
	// fills a caller's buffer, so this is a direct system call; acceptable for a test fixture.
	var name [128]byte
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name[0]))) //nolint:staticcheck // SA1019, see above
	if errno != 0 {
		t.Fatalf("name of the pseudo-terminal: %v", errno)
	}

	slave, err := os.OpenFile(unix.ByteSliceToString(name[:]), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("open the pseudo-terminal: %v", err)
	}
	t.Cleanup(func() { slave.Close() })
	return slave, slave
}

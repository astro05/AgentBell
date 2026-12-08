// SPDX-License-Identifier: MIT

//go:build !windows

package alert

import "syscall"

// ringBell writes one BEL to the terminal this process was started from, and reports whether it
// could. It goes to /dev/tty, never to stdout or stderr, which an Agent may be reading.
//
// These are plain system calls on purpose. The os package would hand a non-blocking file to Go's
// poller, and a write to a terminal that isn't taking output would then wait, with nothing to
// end the wait. Here such a write fails at once (EAGAIN) and the bell is simply not rung.
func ringBell() bool {
	fd, err := syscall.Open("/dev/tty", syscall.O_WRONLY|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
	if err != nil {
		return false // no terminal: an editor's agent, a service, CI
	}
	n, err := syscall.Write(fd, []byte{0x07})
	_ = syscall.Close(fd)
	return err == nil && n == 1
}

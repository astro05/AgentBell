// SPDX-License-Identifier: MIT

package platform

import (
	"bytes"
	"fmt"
	"time"

	"golang.org/x/sys/unix"
)

// snapshot reads the process table once: sysctl kern.proc.all.
func snapshot() (map[int]entry, error) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	table := make(map[int]entry, len(procs))
	for i := range procs {
		k := &procs[i]
		pid := int(k.Proc.P_pid)
		start := fromTimeval(k.Proc.P_starttime)
		table[pid] = entry{
			proc:   Proc{PID: pid, Exe: commName(k.Proc.P_comm[:])},
			parent: int(k.Eproc.Ppid),
			start:  func() time.Time { return start },
		}
	}
	return table, nil
}

// startOf is the start time of the process pid; false when it has exited.
func startOf(pid int) (time.Time, bool) {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || k.Proc.P_pid != int32(pid) {
		return time.Time{}, false
	}
	return fromTimeval(k.Proc.P_starttime), true
}

func fromTimeval(tv unix.Timeval) time.Time {
	return time.Unix(tv.Sec, int64(tv.Usec)*1000).Truncate(time.Millisecond).UTC()
}

// commName is the process's command name: the executable's base name, cut to 16 bytes.
func commName(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(b)
}

// ptyMajor is the major device number of macOS's pseudo-terminals, /dev/ttysNNN.
const ptyMajor = 16

// TTYOf is the controlling terminal of the process pid, e.g. "/dev/ttys003"; "" when it has none
// or it isn't a pseudo-terminal.
func TTYOf(pid int) string {
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || k.Eproc.Tdev == -1 {
		return ""
	}
	dev := uint32(k.Eproc.Tdev)
	if dev>>24 != ptyMajor {
		return ""
	}
	return fmt.Sprintf("/dev/ttys%03d", dev&0xffffff)
}

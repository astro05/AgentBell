// SPDX-License-Identifier: MIT

package platform

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// clockTicks is USER_HZ, the unit of /proc's start times: 100 on every Linux the kernel builds
// for user space, whatever CONFIG_HZ is.
const clockTicks = 100

// snapshot reads the process table once: /proc.
func snapshot() (map[int]entry, error) {
	dir, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	boot := bootTime()
	table := map[int]entry{}
	for _, d := range dir {
		pid, err := strconv.Atoi(d.Name())
		if err != nil {
			continue
		}
		comm, parent, ticks, ok := readStat(pid)
		if !ok {
			continue
		}
		table[pid] = entry{
			proc:   Proc{PID: pid, Exe: exeName(pid, comm)},
			parent: parent,
			start:  func() time.Time { return fromTicks(boot, ticks) },
		}
	}
	return table, nil
}

// startOf is the start time of the process pid; false when it has exited.
func startOf(pid int) (time.Time, bool) {
	_, _, ticks, ok := readStat(pid)
	if !ok {
		return time.Time{}, false
	}
	return fromTicks(bootTime(), ticks), true
}

// readStat reads /proc/<pid>/stat: the command name, the parent and the start time in ticks
// since boot. The name is in parentheses and may hold spaces and parentheses itself, so the
// fields are counted from the last ')'.
func readStat(pid int) (comm string, parent int, ticks uint64, ok bool) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return "", 0, 0, false
	}
	open, end := bytes.IndexByte(b, '('), bytes.LastIndexByte(b, ')')
	if open < 0 || end < open {
		return "", 0, 0, false
	}
	fields := strings.Fields(string(b[end+1:]))
	if len(fields) < 20 { // state(3) ppid(4) … starttime(22), counted from field 3
		return "", 0, 0, false
	}
	parent, err1 := strconv.Atoi(fields[1])
	ticks, err2 := strconv.ParseUint(fields[19], 10, 64)
	if err1 != nil || err2 != nil {
		return "", 0, 0, false
	}
	return string(b[open+1 : end]), parent, ticks, true
}

// exeName is the base name of the process's executable, or its command name (at most 15
// characters) when the executable can't be read (another user's process).
func exeName(pid int, comm string) string {
	if exe, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe"); err == nil {
		return filepath.Base(strings.TrimSuffix(exe, " (deleted)"))
	}
	return comm
}

// bootTime is when the system booted (btime in /proc/stat).
func bootTime() time.Time {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return time.Time{}
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if rest, ok := strings.CutPrefix(line, "btime "); ok {
			if s, err := strconv.ParseInt(strings.TrimSpace(rest), 10, 64); err == nil {
				return time.Unix(s, 0)
			}
		}
	}
	return time.Time{}
}

func fromTicks(boot time.Time, ticks uint64) time.Time {
	if boot.IsZero() {
		return time.Time{}
	}
	return boot.Add(time.Duration(ticks) * time.Second / clockTicks).Truncate(time.Millisecond).UTC()
}

// TTYOf is the terminal device of the process pid's stdin, e.g. "/dev/pts/3"; "" when it has
// none, or it can't be read (another user's process).
func TTYOf(pid int) string {
	dev, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/fd/0")
	if err != nil || (!strings.HasPrefix(dev, "/dev/pts/") && !strings.HasPrefix(dev, "/dev/tty")) {
		return ""
	}
	return dev
}

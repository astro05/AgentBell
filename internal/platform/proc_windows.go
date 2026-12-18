// SPDX-License-Identifier: MIT

package platform

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// snapshot reads the process table once: CreateToolhelp32Snapshot.
func snapshot() (map[int]entry, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap) //nolint:errcheck // only a snapshot
	table := map[int]entry{}
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		pid := int(pe.ProcessID)
		table[pid] = entry{
			proc:   Proc{PID: pid, Exe: windows.UTF16ToString(pe.ExeFile[:])},
			parent: int(pe.ParentProcessID),
			start:  func() time.Time { t, _ := startOf(pid); return t },
		}
	}
	return table, nil
}

// startOf is the creation time of the process pid; false when it can't be opened or has exited.
func startOf(pid int) (time.Time, bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return time.Time{}, false
	}
	defer windows.CloseHandle(h) //nolint:errcheck // only a query handle
	var code uint32
	if windows.GetExitCodeProcess(h, &code) != nil || code != 259 { // STILL_ACTIVE
		return time.Time{}, false
	}
	var created, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) != nil {
		return time.Time{}, false
	}
	return time.Unix(0, created.Nanoseconds()).Truncate(time.Millisecond).UTC(), true
}

// TTYOf is "" on Windows: a console has no device name to look for.
func TTYOf(int) string { return "" }

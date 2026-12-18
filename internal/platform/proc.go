// SPDX-License-Identifier: MIT

package platform

import (
	"errors"
	"time"
)

// Proc is one process as the OS names it (SPEC-001 D18). A pid alone can be reused; pid and
// start time can't.
type Proc struct {
	PID   int
	Start time.Time // the process's start time as the OS gives it, truncated to the millisecond
	Exe   string    // the executable's base name, e.g. "node", "WindowsTerminal.exe"
}

// maxAncestorsTime bounds one look at the process table: notify pays for it (SPEC-001 D18).
const maxAncestorsTime = 50 * time.Millisecond

// errNoProcess is what the process table answers for a pid that isn't there.
var errNoProcess = errors.New("no such process")

// Ancestors returns the parent of pid, its parent, and so on, nearest first, at most max,
// stopping at pid 0/1 or a process that is gone. A parent that started after its child is a
// reused pid: the chain stops there too. One snapshot of the process table; no cgo.
func Ancestors(pid, max int) ([]Proc, error) {
	table, err := snapshot()
	if err != nil {
		return nil, err
	}
	child, ok := table[pid]
	if !ok {
		return nil, errNoProcess
	}
	child.proc.Start = child.start()
	var chain []Proc
	deadline := time.Now().Add(maxAncestorsTime)
	for len(chain) < max && time.Now().Before(deadline) {
		ppid := child.parent
		if ppid <= 1 || ppid == child.proc.PID {
			break
		}
		parent, ok := table[ppid]
		if !ok {
			break
		}
		parent.proc.Start = parent.start()
		if parent.proc.Start.IsZero() || (!child.proc.Start.IsZero() && parent.proc.Start.After(child.proc.Start)) {
			break
		}
		chain = append(chain, parent.proc)
		child = parent
	}
	return chain, nil
}

// ProcOf returns the process pid names now: what a caller that started it (the Wrapper) passes
// on as the Agent process.
func ProcOf(pid int) (Proc, error) {
	table, err := snapshot()
	if err != nil {
		return Proc{}, err
	}
	p, ok := table[pid]
	if !ok {
		return Proc{}, errNoProcess
	}
	p.proc.Start = p.start()
	return p.proc, nil
}

// Alive reports whether a process with p's pid and start time is running.
func Alive(p Proc) bool {
	if p.PID <= 0 {
		return false
	}
	start, ok := startOf(p.PID)
	return ok && start.Equal(p.Start)
}

// entry is one process of a snapshot. Its start time is read when it is needed (start): on
// Windows that costs a handle per process.
type entry struct {
	proc   Proc
	parent int
	start  func() time.Time
}

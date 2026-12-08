// SPDX-License-Identifier: MIT

package platform

import (
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// processTree is a started program and everything it starts: one Job object.
type processTree struct{ job windows.Handle }

// killOnClose makes a job end its processes when its last handle closes. A package variable: its
// address is passed to Windows as a number, so it must not be a stack value that can move.
var killOnClose = windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
	BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
		LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
	},
}

// startTree starts cmd inside a new Job object. The program starts suspended and runs only once
// it is in the job, so nothing it starts can be outside it. The job also ends its processes when
// its handle closes, so no player outlives AgentBell.
func startTree(cmd *exec.Cmd) (*processTree, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&killOnClose)), uint32(unsafe.Sizeof(killOnClose)))
	if err != nil {
		_ = windows.CloseHandle(job)
		return nil, err
	}

	// CREATE_NO_WINDOW: a console program must not open a console window on the user's desktop.
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED | windows.CREATE_NO_WINDOW}
	if err := cmd.Start(); err != nil {
		_ = windows.CloseHandle(job)
		return nil, err
	}
	pid := uint32(cmd.Process.Pid)
	err = assignToJob(job, pid)
	if err == nil {
		err = resume(pid)
	}
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = windows.CloseHandle(job)
		return nil, err
	}
	return &processTree{job: job}, nil
}

// kill ends every process of the job. It can't fail usefully: a job that is empty is the goal.
func (t *processTree) kill() { _ = windows.TerminateJobObject(t.job, 1) }

func (t *processTree) release() { _ = windows.CloseHandle(t.job) }

func assignToJob(job windows.Handle, pid uint32) error {
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process) //nolint:errcheck // only a handle of our own child
	return windows.AssignProcessToJobObject(job, process)
}

// resume lets a process started with CREATE_SUSPENDED run. os/exec doesn't hand out the handle of
// the new process's thread, so its threads are looked up among the system's. Every one is
// resumed: security software may have added threads of its own, and resuming a thread that
// isn't suspended does nothing.
func resume(pid uint32) error {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snapshot) //nolint:errcheck // only a snapshot
	var entry windows.ThreadEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	resumed := 0
	for err = windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}
		thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if err != nil {
			return err
		}
		_, err = windows.ResumeThread(thread)
		_ = windows.CloseHandle(thread)
		if err != nil {
			return err
		}
		resumed++
	}
	if resumed == 0 {
		return fmt.Errorf("process %d has no thread to resume: %w", pid, err)
	}
	return nil
}

// detached gives a new process no console at all and a process group of its own, so no console
// window opens and no Ctrl+C meant for the caller reaches it (SPEC-001 D8).
func detached() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP,
	}
}

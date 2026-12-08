// SPDX-License-Identifier: MIT

//go:build !windows

package platform

import (
	"os/exec"
	"syscall"
)

// processTree is a started program and everything it starts: one process group.
type processTree struct{ pgid int }

// startTree starts cmd as the leader of a new process group, which its children join.
func startTree(cmd *exec.Cmd) (*processTree, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &processTree{pgid: cmd.Process.Pid}, nil
}

// kill ends every process of the group. It can't fail usefully: a group that is gone is the goal.
func (t *processTree) kill() { _ = syscall.Kill(-t.pgid, syscall.SIGKILL) }

func (t *processTree) release() {}

// detached makes a new process the leader of a session of its own: no controlling terminal, and
// no signal meant for the caller's group (Ctrl+C, a closed terminal) reaches it.
func detached() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }

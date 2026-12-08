// SPDX-License-Identifier: MIT

//go:build !windows

package e2e

import (
	"context"
	"os/exec"
)

// hookCommand knows the shells of Windows only.
func hookCommand(context.Context, string, string, ...string) (*exec.Cmd, bool) { return nil, false }

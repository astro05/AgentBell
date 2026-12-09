// SPDX-License-Identifier: MIT

package platform

import (
	"io/fs"
	"strings"
)

// IsWSL is true inside WSL 1/2: /proc/sys/kernel/osrelease contains "microsoft" (any case), or
// WSL_DISTRO_NAME is set. cmd/agentbell passes os.ReadFile and os.Getenv; tests inject both.
func IsWSL(readFile func(name string) ([]byte, error), getenv func(string) string) bool {
	if getenv("WSL_DISTRO_NAME") != "" {
		return true
	}
	release, err := readFile("/proc/sys/kernel/osrelease")
	return err == nil && strings.Contains(strings.ToLower(string(release)), "microsoft")
}

// HostPowerShellFallback is where the Windows host's Windows PowerShell is from WSL when it isn't
// on PATH: WSL can leave Windows' folders off PATH (appendWindowsPath=false).
const HostPowerShellFallback = "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"

// HostPowerShell returns the path of the Windows host's powershell.exe, as seen from WSL: the one
// found on PATH, else HostPowerShellFallback when it exists; "" when there is none (Windows
// interop is off, or C: isn't mounted).
func HostPowerShell(lookPath func(string) (string, error), stat func(string) (fs.FileInfo, error)) string {
	if path, err := lookPath("powershell.exe"); err == nil {
		return path
	}
	if _, err := stat(HostPowerShellFallback); err == nil {
		return HostPowerShellFallback
	}
	return ""
}

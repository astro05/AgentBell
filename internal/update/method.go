// SPDX-License-Identifier: MIT

// Package update is `agentbell update`: it finds how AgentBell was installed, and updates a copy
// installed by script or by hand from the GitHub release, after checking its checksum
// (SPEC-Distribution-001 D12). It is the only package that uses the network (INV-06).
package update

import (
	"os"
	"path/filepath"
	"strings"
)

// Method is how the running copy of AgentBell was installed.
type Method string

// The install methods (SPEC-Distribution-001 §3.1). Only a standalone copy updates itself.
const (
	Homebrew   Method = "homebrew"
	Scoop      Method = "scoop"
	WinGet     Method = "winget"
	Go         Method = "go"
	Standalone Method = "standalone"
)

// Command is how a copy installed with m is updated; "" for a standalone copy.
func (m Method) Command() string {
	switch m {
	case Homebrew:
		return "brew upgrade agentbell"
	case Scoop:
		return "scoop update agentbell"
	case WinGet:
		return "winget upgrade astro05.AgentBell"
	case Go:
		return "go install github.com/astro05/AgentBell/cmd/agentbell@latest"
	}
	return ""
}

// DetectMethod tells from the executable's path, with links resolved, how AgentBell was installed.
// Paths are matched as goos writes them, without regard to case on Windows and macOS.
func DetectMethod(exe string, goos string, getenv func(string) string, home string) Method {
	norm := func(p string) string {
		if goos == "windows" {
			p = strings.ReplaceAll(p, "/", `\`)
		}
		if goos == "windows" || goos == "darwin" {
			p = strings.ToLower(p)
		}
		return strings.TrimRight(p, `/\`)
	}
	sep := "/"
	if goos == "windows" {
		sep = `\`
	}
	path := norm(exe)
	switch {
	case strings.Contains(path, norm("/Cellar/agentbell")+sep):
		return Homebrew
	case goos == "windows" && strings.Contains(path, norm(`\scoop\apps\agentbell\`)+`\`):
		return Scoop
	case goos == "windows" && strings.Contains(path, norm(`\Microsoft\WinGet\Packages\astro05.AgentBell`)):
		return WinGet
	}

	dir := path
	if i := strings.LastIndex(path, sep); i >= 0 {
		dir = path[:i]
	}
	var goBins []string
	if bin := getenv("GOBIN"); bin != "" {
		goBins = append(goBins, bin)
	}
	gopath := getenv("GOPATH")
	if gopath == "" && home != "" {
		gopath = strings.TrimRight(home, `/\`) + sep + "go"
	}
	listSep := ":"
	if goos == "windows" {
		listSep = ";"
	}
	for _, p := range strings.Split(gopath, listSep) {
		if p != "" {
			goBins = append(goBins, strings.TrimRight(p, `/\`)+sep+"bin")
		}
	}
	for _, bin := range goBins {
		if norm(bin) == dir {
			return Go
		}
	}
	return Standalone
}

// CleanupOld deletes <exe>.old next to the running executable, which a Windows update or
// reinstall leaves behind while the old copy still runs (D9, D12). It is silent and best effort:
// a copy still running keeps its file until a later start (EC-16).
func CleanupOld() {
	exe, err := executable()
	if err != nil {
		return
	}
	_ = os.Remove(exe + ".old")
}

// executable is the running program's path, with links resolved.
func executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe, nil
}

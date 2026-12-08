// SPDX-License-Identifier: MIT

// Package platform holds what differs per OS: folders, terminal detection, WSL, and processes
// (SPEC-001 §3.1).
package platform

import (
	"os"

	"golang.org/x/term"
)

// TerminalMode says whether a person can answer a prompt, and how.
type TerminalMode int

const (
	TerminalNone TerminalMode = iota // no person can answer (pipes, CI, agent hooks)
	TerminalRaw                      // key-by-key input
	TerminalLine                     // line-based input only, e.g. Git Bash's mintty
)

// DetectTerminal tells how a person can answer on stdin, with output shown on stdout.
func DetectTerminal(stdin, stdout *os.File, getenv func(string) string) TerminalMode {
	if stdin == nil || stdout == nil {
		return TerminalNone
	}
	if term.IsTerminal(int(stdin.Fd())) && term.IsTerminal(int(stdout.Fd())) {
		return TerminalRaw
	}
	// mintty gives programs pipes, not a console, so x/term can't see it (SPEC-001 D9).
	if getenv("MSYSTEM") != "" && isMSYSPty(stdin) {
		return TerminalLine
	}
	return TerminalNone
}

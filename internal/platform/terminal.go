// SPDX-License-Identifier: MIT

// Package platform holds what differs per OS: folders, terminal detection, WSL, and processes
// (SPEC-001 §3.1).
package platform

import (
	"errors"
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

// ErrNotTerminal is what RawTerminal answers when in or out is no terminal.
var ErrNotTerminal = errors.New("not a terminal")

// RawTerminal switches the terminal of in to key-by-key input without echo, for a picker drawn
// on out, which must be a terminal too (SPEC-Setup-001 D9). It returns the width of out in
// columns (0 when unknown) and a function that puts both back as they were.
func RawTerminal(in, out *os.File) (width int, restore func(), err error) {
	if in == nil || out == nil || !term.IsTerminal(int(in.Fd())) || !term.IsTerminal(int(out.Fd())) {
		return 0, nil, ErrNotTerminal
	}
	if w, _, err := term.GetSize(int(out.Fd())); err == nil {
		width = w
	}
	state, err := term.MakeRaw(int(in.Fd()))
	if err != nil {
		return 0, nil, err
	}
	undo := enableEscapes(out)
	return width, func() {
		undo()
		_ = term.Restore(int(in.Fd()), state)
	}, nil
}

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

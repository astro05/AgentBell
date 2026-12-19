// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/astro05/AgentBell/internal/cli/ui"
	"github.com/astro05/AgentBell/internal/platform"
)

// ErrInterrupted is what a command returns when the person cancels at a prompt by a key (Esc, q,
// or Ctrl+C read as a key in raw mode): Run exits 130 and prints and logs nothing, as after the
// signal (SPEC-Setup-001 EC-22).
var ErrInterrupted = errors.New("interrupted")

// Answerable reports whether a person is there to answer a prompt, key by key or line by line.
func (e Env) Answerable() bool { return e.Terminal != platform.TerminalNone }

// RawTerminal switches the terminal to key-by-key input for a picker drawn on Stderr, and
// returns the width of Stderr and what puts the terminal back. It fails when there is no such
// terminal: then a person can still answer line by line if Answerable says so.
func (e Env) RawTerminal() (width int, restore func(), err error) {
	in, okIn := e.Stdin.(*os.File)
	out, okOut := e.Stderr.(*os.File)
	if !okIn || !okOut || e.Terminal != platform.TerminalRaw {
		return 0, nil, platform.ErrNotTerminal
	}
	return platform.RawTerminal(in, out)
}

// Confirm asks a yes/no question on Stderr, as `? <question> [y/N] ` with the ? in cyan on a
// terminal with colour, and reads the answer from Stdin. When no person can answer
// (TerminalNone) it asks nothing and returns an E_NEEDS_TERMINAL error naming flag, the flag that
// answers yes. Ctrl+C while waiting returns context.Canceled, which Run turns into 130.
func (e Env) Confirm(question, flag string) (bool, error) {
	if e.Terminal == platform.TerminalNone {
		return false, &Error{
			Code:    "E_NEEDS_TERMINAL",
			Exit:    exitUsage,
			Message: "there is no terminal to ask for confirmation; run it again with " + flag,
		}
	}
	fmt.Fprintf(e.Stderr, "%s %s [y/N] ", e.ErrStyle().Mark(ui.MarkAsk), question)
	answer := make(chan string, 1)
	go func() { answer <- readLine(e.Stdin) }()
	select {
	case <-e.interrupted:
		return false, context.Canceled
	case line := <-answer:
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes":
			return true, nil
		}
		return false, nil
	}
}

// Ask asks a question whose answer is yes unless the person says no, as `? <question> [Y/n] ` on
// Stderr: Enter, y or yes is yes; n or no is no; anything else is asked once more, then yes. When
// no person can answer (TerminalNone) it asks nothing and returns yes (REQ-Setup-001 D2). Ctrl+C
// while waiting returns context.Canceled, which Run turns into 130.
func (e Env) Ask(question string) (bool, error) {
	if e.Terminal == platform.TerminalNone {
		return true, nil
	}
	for range 2 {
		fmt.Fprintf(e.Stderr, "%s %s [Y/n] ", e.ErrStyle().Mark(ui.MarkAsk), question)
		answer := make(chan string, 1)
		go func() { answer <- readLine(e.Stdin) }()
		select {
		case <-e.interrupted:
			return false, context.Canceled
		case line := <-answer:
			switch strings.ToLower(strings.TrimSpace(line)) {
			case "", "y", "yes":
				return true, nil
			case "n", "no":
				return false, nil
			}
		}
	}
	return true, nil
}

// readLine reads one line from r a byte at a time, so that nothing after the newline is taken
// from r: a buffered reader would swallow input meant for the next question.
func readLine(r io.Reader) string {
	var line []byte
	b := make([]byte, 1)
	for {
		n, err := r.Read(b)
		if n == 1 {
			if b[0] == '\n' {
				break
			}
			line = append(line, b[0])
		}
		if err != nil {
			break
		}
	}
	return string(line)
}

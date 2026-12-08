// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/astro05/AgentBell/internal/platform"
)

// Confirm asks a yes/no question on Stderr and reads the answer from Stdin. When no person can
// answer (TerminalNone) it asks nothing and returns an E_NEEDS_TERMINAL error naming flag, the
// flag that answers yes. Ctrl+C while waiting returns context.Canceled, which Run turns into 130.
func (e Env) Confirm(question, flag string) (bool, error) {
	if e.Terminal == platform.TerminalNone {
		return false, &Error{
			Code:    "E_NEEDS_TERMINAL",
			Exit:    exitUsage,
			Message: "there is no terminal to ask for confirmation; run it again with " + flag,
		}
	}
	fmt.Fprintf(e.Stderr, "%s [y/N] ", question)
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

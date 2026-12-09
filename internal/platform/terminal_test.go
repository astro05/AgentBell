// SPDX-License-Identifier: MIT

package platform_test

import (
	"errors"
	"os"
	"reflect"
	"testing"

	"golang.org/x/term"

	"github.com/astro05/AgentBell/internal/platform"
)

func noEnv(string) string { return "" }

func TestDetectTerminal(t *testing.T) {
	t.Run("SPEC-001-AC-12 a terminal is raw, pipes are none", func(t *testing.T) {
		in, out := openTerminal(t)
		if got := platform.DetectTerminal(in, out, noEnv); got != platform.TerminalRaw {
			t.Errorf("terminal: got %v; want TerminalRaw", got)
		}

		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		defer w.Close()
		if got := platform.DetectTerminal(r, w, noEnv); got != platform.TerminalNone {
			t.Errorf("pipes: got %v; want TerminalNone", got)
		}
	})
}

func TestRawTerminal(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-33 the picker's terminal is raw until it is put back", func(t *testing.T) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		defer w.Close()
		if _, _, err := platform.RawTerminal(r, w); !errors.Is(err, platform.ErrNotTerminal) {
			t.Errorf("pipes: %v; want ErrNotTerminal", err)
		}

		in, out := openTerminal(t)
		before, err := term.GetState(int(in.Fd()))
		if err != nil {
			t.Fatal(err)
		}
		_, restore, err := platform.RawTerminal(in, out)
		if err != nil {
			t.Fatalf("RawTerminal: %v", err)
		}
		raw, err := term.GetState(int(in.Fd()))
		restore()
		after, _ := term.GetState(int(in.Fd()))
		if err != nil || reflect.DeepEqual(raw, before) {
			t.Error("the terminal is in the same mode as before: not raw")
		}
		if !reflect.DeepEqual(after, before) {
			t.Error("restore didn't put the terminal back as it was")
		}
	})
}

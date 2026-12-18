// SPDX-License-Identifier: MIT

package platform_test

import (
	"fmt"
	"os"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/astro05/AgentBell/internal/platform"
)

// openTerminal opens this process's console input and screen buffer, creating a console first
// when the process has none (as on CI runners), and freeing it again after the test.
func openTerminal(t *testing.T) (stdin, stdout *os.File) {
	t.Helper()
	open := func() (in, out *os.File, err error) {
		if in, err = os.OpenFile("CONIN$", os.O_RDWR, 0); err != nil {
			return nil, nil, err
		}
		if out, err = os.OpenFile("CONOUT$", os.O_RDWR, 0); err != nil {
			in.Close()
			return nil, nil, err
		}
		return in, out, nil
	}
	in, out, err := open()
	if err != nil {
		kernel32 := windows.NewLazySystemDLL("kernel32.dll")
		if ok, _, callErr := kernel32.NewProc("AllocConsole").Call(); ok == 0 {
			t.Fatalf("no console (%v), and AllocConsole failed: %v", err, callErr)
		}
		t.Cleanup(func() { _, _, _ = kernel32.NewProc("FreeConsole").Call() })
		if in, out, err = open(); err != nil {
			t.Fatalf("open the new console: %v", err)
		}
	}
	t.Cleanup(func() { in.Close(); out.Close() }) // runs before FreeConsole
	return in, out
}

func TestDetectTerminalMintty(t *testing.T) {
	t.Run("SPEC-001-AC-12 Git Bash's mintty pipe is a line terminal", func(t *testing.T) {
		// The name has mintty's form; the process id keeps parallel test runs apart.
		name := fmt.Sprintf(`\\.\pipe\msys-%016x-pty0-from-master`, os.Getpid())
		server, err := windows.CreateNamedPipe(windows.StringToUTF16Ptr(name),
			windows.PIPE_ACCESS_DUPLEX, windows.PIPE_TYPE_BYTE, 1, 4096, 4096, 0, nil)
		if err != nil {
			t.Fatalf("CreateNamedPipe: %v", err)
		}
		defer windows.CloseHandle(server)
		stdin, err := os.OpenFile(name, os.O_RDWR, 0)
		if err != nil {
			t.Fatalf("open %s: %v", name, err)
		}
		defer stdin.Close()
		r, stdout, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		defer stdout.Close()

		mingw := func(k string) string {
			if k == "MSYSTEM" {
				return "MINGW64"
			}
			return ""
		}
		if got := platform.DetectTerminal(stdin, stdout, mingw); got != platform.TerminalLine {
			t.Errorf("mintty pipe with MSYSTEM=MINGW64: got %v; want TerminalLine", got)
		}
		if got := platform.DetectTerminal(stdin, stdout, noEnv); got != platform.TerminalNone {
			t.Errorf("same pipe without MSYSTEM: got %v; want TerminalNone", got)
		}
	})
}

func TestConsoleMintty(t *testing.T) {
	t.Run("SPEC-001-AC-57 Git Bash's mintty pipe shows colour, its width unknown", func(t *testing.T) {
		// mintty's output pipe; the process id keeps parallel test runs apart.
		name := fmt.Sprintf(`\\.\pipe\msys-%016x-pty0-to-master`, os.Getpid())
		server, err := windows.CreateNamedPipe(windows.StringToUTF16Ptr(name),
			windows.PIPE_ACCESS_DUPLEX, windows.PIPE_TYPE_BYTE, 1, 4096, 4096, 0, nil)
		if err != nil {
			t.Fatalf("CreateNamedPipe: %v", err)
		}
		defer windows.CloseHandle(server)
		out, err := os.OpenFile(name, os.O_RDWR, 0)
		if err != nil {
			t.Fatalf("open %s: %v", name, err)
		}
		defer out.Close()
		r, ordinary, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		defer ordinary.Close()

		mingw := func(k string) string {
			if k == "MSYSTEM" {
				return "MINGW64"
			}
			return ""
		}
		for _, c := range []struct {
			name   string
			f      *os.File
			getenv func(string) string
			colour bool
		}{
			{"the mintty pipe with MSYSTEM=MINGW64", out, mingw, true},
			{"the mintty pipe without MSYSTEM", out, noEnv, false},
			{"an ordinary pipe with MSYSTEM=MINGW64", ordinary, mingw, false},
		} {
			width, colour, restore := platform.Console(c.f, c.getenv)
			restore()
			if width != 0 || colour != c.colour {
				t.Errorf("%s: width %d, colour %v; want width 0, colour %v", c.name, width, colour, c.colour)
			}
		}
	})
}

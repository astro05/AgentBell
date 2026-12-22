// SPDX-License-Identifier: MIT

package tray

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/astro05/AgentBell/internal/cli"
)

// consoleReport names the file a copy of this test program, started as the login entry starts
// the Tray, writes what it sees of its console window to.
const consoleReport = "AGENTBELL_TEST_CONSOLE_REPORT"

func TestMain(m *testing.M) {
	if report := os.Getenv(consoleReport); report != "" {
		reportConsole(report)
		return
	}
	os.Exit(m.Run())
}

// reportConsole writes "visible" to report once this process's console has a window on the
// desktop, its own or the terminal's that hosts it, and "hidden" when none came in 1.5 s.
func reportConsole(report string) {
	user32 := windows.NewLazySystemDLL("user32.dll")
	visible := func(hwnd uintptr) bool {
		if hwnd == 0 {
			return false
		}
		v, _, _ := user32.NewProc("IsWindowVisible").Call(hwnd)
		return v != 0
	}
	const gaRootOwner = 3
	seen := "hidden"
	for deadline := time.Now().Add(1500 * time.Millisecond); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		hwnd, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
		owner, _, _ := user32.NewProc("GetAncestor").Call(hwnd, gaRootOwner)
		if visible(hwnd) || visible(owner) {
			seen = "visible"
			break
		}
	}
	if err := os.WriteFile(report+".tmp", []byte(seen), 0o600); err == nil {
		_ = os.Rename(report+".tmp", report)
	}
}

func TestLoginStart(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-52 the login entry starts the program with no window", func(t *testing.T) {
		t.Cleanup(SetRunKey(`Software\AgentBell-test\Run`))
		env := cli.Env{Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{}, Getenv: func(string) string { return "" }}
		tr := New(Deps{GOOS: "windows", Exe: os.Executable})
		if err := tr.autostartCommand(env, "on"); err != nil {
			t.Fatal(err)
		}
		line := readRunValue(t, runKey)

		// As Windows starts a Run value at login: the command line as written, a console of its
		// own, no standard handles given.
		report := filepath.Join(t.TempDir(), "console")
		t.Setenv(consoleReport, report)
		cmdLine, err := windows.UTF16PtrFromString(line)
		if err != nil {
			t.Fatal(err)
		}
		var pi windows.ProcessInformation
		si := windows.StartupInfo{Cb: uint32(unsafe.Sizeof(windows.StartupInfo{}))}
		if err := windows.CreateProcess(nil, cmdLine, nil, nil, false, windows.CREATE_NEW_CONSOLE, nil, nil, &si, &pi); err != nil {
			t.Fatalf("starting %q: %v", line, err)
		}
		t.Cleanup(func() {
			_, _ = windows.WaitForSingleObject(pi.Process, 5000)
			_ = windows.CloseHandle(pi.Thread)
			_ = windows.CloseHandle(pi.Process)
		})

		var got []byte
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if got, err = os.ReadFile(report); err == nil {
				break
			}
		}
		if string(got) != "hidden" {
			t.Fatalf("the program started by %q reports its console window %q, want hidden", line, got)
		}
	})
}

// readRunValue is the AgentBell value of key under HKCU; the key goes when the test ends.
func readRunValue(t *testing.T, key string) string {
	t.Helper()
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, key)
		_ = registry.DeleteKey(registry.CURRENT_USER, `Software\AgentBell-test`)
	})
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	v, _, err := k.GetStringValue(runValue)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

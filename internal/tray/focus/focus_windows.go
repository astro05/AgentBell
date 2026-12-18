// SPDX-License-Identifier: MIT

package focus

import (
	"errors"
	"slices"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/astro05/AgentBell/internal/platform"
)

// winAPI is what Go to calls of user32 and kernel32; tests give their own (AC-15).
type winAPI interface {
	consoleOf(pid int) windows.HWND // the console window of the process, by attaching to its console; 0 when none
	topWindows() []windows.HWND     // the visible top-level windows, front first
	pidOf(h windows.HWND) int
	isIconic(h windows.HWND) bool
	restore(h windows.HWND)
	setForeground(h windows.HWND) bool
	exeOf(pid int) string // the process's executable name; "" when unknown
}

// nativeCalls are the calls of this OS. api nil: the real ones.
type nativeCalls struct{ api winAPI }

func (n nativeCalls) win() winAPI {
	if n.api == nil {
		return user32{}
	}
	return n.api
}

// front restores h when minimised and makes it the foreground window.
func front(api winAPI, h windows.HWND) error {
	if api.isIconic(h) {
		api.restore(h)
	}
	if !api.setForeground(h) {
		return errors.New("the system kept the window from coming forward")
	}
	return nil
}

func (n nativeCalls) consoleWindow(pids []int) error {
	api := n.win()
	for _, pid := range pids {
		if h := api.consoleOf(pid); h != 0 {
			return front(api, h)
		}
	}
	// The console's own window may be owned by a process of the chain (EnumWindows).
	for _, h := range api.topWindows() {
		if slices.Contains(pids, api.pidOf(h)) {
			return front(api, h)
		}
	}
	return errors.New("no console window of the agent's processes")
}

func (n nativeCalls) appWindow(exe string, pids []int) error {
	api := n.win()
	var latest windows.HWND
	for _, h := range api.topWindows() {
		pid := api.pidOf(h)
		if exeName(api.exeOf(pid)) != exe {
			continue
		}
		if slices.Contains(pids, pid) {
			return front(api, h)
		}
		if latest == 0 {
			latest = h // the front-most one: the most recently used
		}
	}
	if latest == 0 {
		return errors.New("no " + exe + " window")
	}
	return front(api, latest)
}

func (nativeCalls) konsole(string, string) error { return errNotHere }

// user32 is winAPI through the system DLLs.
type user32 struct{}

var (
	user32DLL                    = windows.NewLazySystemDLL("user32.dll")
	kernel32DLL                  = windows.NewLazySystemDLL("kernel32.dll")
	procEnumWindows              = user32DLL.NewProc("EnumWindows")
	procIsWindowVisible          = user32DLL.NewProc("IsWindowVisible")
	procIsIconic                 = user32DLL.NewProc("IsIconic")
	procShowWindow               = user32DLL.NewProc("ShowWindow")
	procSetForegroundWindow      = user32DLL.NewProc("SetForegroundWindow")
	procGetWindowThreadProcessID = user32DLL.NewProc("GetWindowThreadProcessId")
	procAttachConsole            = kernel32DLL.NewProc("AttachConsole")
	procFreeConsole              = kernel32DLL.NewProc("FreeConsole")
	procGetConsoleWindow         = kernel32DLL.NewProc("GetConsoleWindow")
)

const swRestore = 9

func (user32) consoleOf(pid int) windows.HWND {
	// The Tray has no console of its own; it borrows the agent's for a moment.
	_, _, _ = procFreeConsole.Call()
	if ok, _, _ := procAttachConsole.Call(uintptr(pid)); ok == 0 {
		return 0
	}
	h, _, _ := procGetConsoleWindow.Call()
	_, _, _ = procFreeConsole.Call()
	if h == 0 {
		return 0
	}
	if visible, _, _ := procIsWindowVisible.Call(h); visible == 0 {
		return 0 // a pseudo console (Windows Terminal, VS Code) has an invisible window
	}
	return windows.HWND(h)
}

// enumerating holds the windows EnumWindows finds; one callback serves every call (Go keeps a
// callback for the life of the process, and has room for a limited number).
var (
	enumerating sync.Mutex
	enumFound   []windows.HWND
	enumWindow  = syscall.NewCallback(func(h uintptr, _ uintptr) uintptr {
		if visible, _, _ := procIsWindowVisible.Call(h); visible != 0 {
			enumFound = append(enumFound, windows.HWND(h))
		}
		return 1
	})
)

func (user32) topWindows() []windows.HWND {
	enumerating.Lock()
	defer enumerating.Unlock()
	enumFound = nil
	_, _, _ = procEnumWindows.Call(enumWindow, 0)
	return enumFound
}

func (user32) pidOf(h windows.HWND) int {
	var pid uint32
	_, _, _ = procGetWindowThreadProcessID.Call(uintptr(h), uintptr(unsafe.Pointer(&pid)))
	return int(pid)
}

func (user32) isIconic(h windows.HWND) bool {
	r, _, _ := procIsIconic.Call(uintptr(h))
	return r != 0
}

func (user32) restore(h windows.HWND) { _, _, _ = procShowWindow.Call(uintptr(h), swRestore) }

func (user32) setForeground(h windows.HWND) bool {
	r, _, _ := procSetForegroundWindow.Call(uintptr(h))
	return r != 0
}

func (user32) exeOf(pid int) string {
	p, err := platform.ProcOf(pid)
	if err != nil {
		return ""
	}
	return p.Exe
}

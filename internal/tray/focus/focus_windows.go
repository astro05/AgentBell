// SPDX-License-Identifier: MIT

package focus

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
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
	classOf(h windows.HWND) string
	titleOf(h windows.HWND) string
	// terminalOf is the Windows Terminal window that hosts the console of pid: the owner of its
	// pseudo console window; 0 when there is none. With selectTab it also brings to the front
	// the pane that shows that console, selecting its tab, and says whether it found it (D21).
	terminalOf(pid int, selectTab bool) (win windows.HWND, selected bool)
}

// consoleClass is the class of a classic console window.
const consoleClass = "ConsoleWindowClass"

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
	// The console's own window may be owned by a process of the chain (EnumWindows): a console
	// window only, not the window of an editor the Agent runs in (D21).
	for _, h := range api.topWindows() {
		if slices.Contains(pids, api.pidOf(h)) && api.classOf(h) == consoleClass {
			return front(api, h)
		}
	}
	return errors.New("no console window of the agent's processes")
}

func (n nativeCalls) terminalTab(pids []int) error {
	api := n.win()
	for _, pid := range pids {
		win, _ := api.terminalOf(pid, false)
		if win == 0 {
			continue
		}
		// The window comes forward first: Windows Terminal takes about 2 s to select a tab or a
		// pane of a window in the background, and a few ms in the foreground.
		early := front(api, win)
		if _, selected := api.terminalOf(pid, true); !selected {
			return errors.New("its tab wasn't found in the Windows Terminal window")
		}
		if early == nil {
			return nil
		}
		return front(api, win)
	}
	return errNotHere
}

func (n nativeCalls) editorWindow(exe, folder string) error {
	api := n.win()
	// Whether a process is the editor, looked up once per process: the title is checked first,
	// as looking up a process's program takes far longer.
	editor := map[int]bool{}
	isEditor := func(h windows.HWND) bool {
		pid := api.pidOf(h)
		is, ok := editor[pid]
		if !ok {
			is = exeName(api.exeOf(pid)) == exe
			editor[pid] = is
		}
		return is
	}
	var titled []windows.HWND
	for _, h := range api.topWindows() {
		if api.titleOf(h) != "" {
			titled = append(titled, h)
		}
	}
	// The title names the window's folder (VS Code's rootName): the project, or a folder above
	// it that is open as the window's folder.
	for dir := folder; dir != ""; {
		name := filepath.Base(dir)
		for _, h := range titled {
			if slices.Contains(titleParts(api.titleOf(h)), name) && isEditor(h) {
				return front(api, h)
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	var all []windows.HWND
	for _, h := range titled {
		if isEditor(h) {
			all = append(all, h)
		}
	}
	if len(all) == 1 {
		return front(api, all[0])
	}
	return errors.New("no " + exe + " window shows the project")
}

// titleParts are the parts of an editor's window title: "● main.go - shop (Workspace) - Visual
// Studio Code" is "main.go", "shop", "Visual Studio Code".
func titleParts(title string) []string {
	var out []string
	for _, part := range strings.Split(strings.ReplaceAll(title, " — ", " - "), " - ") {
		out = append(out, strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(part), "● "), " (Workspace)"))
	}
	return out
}

func (n nativeCalls) terminalWindow(pids []int) error {
	api := n.win()
	for _, pid := range pids {
		if win, _ := api.terminalOf(pid, false); win != 0 {
			return front(api, win)
		}
	}
	return errNotHere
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
	user32DLL                       = windows.NewLazySystemDLL("user32.dll")
	kernel32DLL                     = windows.NewLazySystemDLL("kernel32.dll")
	procEnumWindows                 = user32DLL.NewProc("EnumWindows")
	procIsWindowVisible             = user32DLL.NewProc("IsWindowVisible")
	procIsIconic                    = user32DLL.NewProc("IsIconic")
	procShowWindow                  = user32DLL.NewProc("ShowWindow")
	procSetForegroundWindow         = user32DLL.NewProc("SetForegroundWindow")
	procGetWindowThreadProcessID    = user32DLL.NewProc("GetWindowThreadProcessId")
	procAttachConsole               = kernel32DLL.NewProc("AttachConsole")
	procFreeConsole                 = kernel32DLL.NewProc("FreeConsole")
	procGetConsoleWindow            = kernel32DLL.NewProc("GetConsoleWindow")
	procGetConsoleTitleW            = kernel32DLL.NewProc("GetConsoleTitleW")
	procSetConsoleTitleW            = kernel32DLL.NewProc("SetConsoleTitleW")
	procReadConsoleOutputCharacterW = kernel32DLL.NewProc("ReadConsoleOutputCharacterW")
	procGetWindow                   = user32DLL.NewProc("GetWindow")
	procGetClassNameW               = user32DLL.NewProc("GetClassNameW")
	procGetWindowTextW              = user32DLL.NewProc("GetWindowTextW")
)

// consoles serialises the borrowing of an Agent's console: a process has one console at a time.
var consoles sync.Mutex

const swRestore = 9

func (user32) consoleOf(pid int) windows.HWND {
	consoles.Lock()
	defer consoles.Unlock()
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
	// The process's own image name: far quicker than a snapshot of every process.
	if h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid)); err == nil {
		defer func() { _ = windows.CloseHandle(h) }()
		buf := make([]uint16, windows.MAX_LONG_PATH)
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil {
			return windows.UTF16ToString(buf[:n])
		}
	}
	p, err := platform.ProcOf(pid)
	if err != nil {
		return ""
	}
	return p.Exe
}

func (user32) titleOf(h windows.HWND) string {
	buf := make([]uint16, 512)
	n, _, _ := procGetWindowTextW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n])
}

func (user32) classOf(h windows.HWND) string {
	buf := make([]uint16, 256)
	n, _, _ := procGetClassNameW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n])
}

// The window class of Windows Terminal, and GetWindow's GW_OWNER.
const (
	terminalClass = "CASCADIA_HOSTING_WINDOW_CLASS"
	gwOwner       = 4
)

func (u user32) terminalOf(pid int, selectTab bool) (windows.HWND, bool) {
	consoles.Lock()
	defer consoles.Unlock()
	_, _, _ = procFreeConsole.Call()
	if ok, _, _ := procAttachConsole.Call(uintptr(pid)); ok == 0 {
		return 0, false
	}
	defer func() { _, _, _ = procFreeConsole.Call() }()
	// Windows Terminal owns the pseudo console window of each of its panes.
	pseudo, _, _ := procGetConsoleWindow.Call()
	if pseudo == 0 {
		return 0, false
	}
	owner, _, _ := procGetWindow.Call(pseudo, gwOwner)
	win := windows.HWND(owner)
	if win == 0 || u.classOf(win) != terminalClass {
		return 0, false
	}
	if !selectTab {
		return win, false
	}
	// A pane, and the tab whose active pane it is, show the title of its console: for a moment
	// the console gets a title of its own, by which UI Automation finds the pane; then it gets
	// its title back.
	old, ok := consoleTitle()
	if !ok {
		return win, false
	}
	marker := fmt.Sprintf("AgentBell %x", time.Now().UnixNano()&0xffffffff)
	defer setConsoleTitle(old)
	return win, selectPaneNamed(win, marker, consoleScreen(), func() { setConsoleTitle(marker) })
}

// consoleScreen is what the console this process is attached to shows: its window's size and
// lines. By it the pane is looked for first: Windows Terminal sizes each pane's console to the
// pane. Empty when it can't be read.
func consoleScreen() screen {
	name, _ := windows.UTF16PtrFromString("CONOUT$")
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return screen{}
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var info windows.ConsoleScreenBufferInfo
	if windows.GetConsoleScreenBufferInfo(h, &info) != nil {
		return screen{}
	}
	w := info.Window
	s := screen{cols: int(w.Right-w.Left) + 1, rows: int(w.Bottom-w.Top) + 1}
	if s.cols <= 0 || s.rows <= 0 || s.cols > 1000 || s.rows > 1000 {
		return screen{}
	}
	buf := make([]uint16, s.cols)
	for y := w.Top; y <= w.Bottom; y++ {
		var n uint32
		at := uintptr(uint32(uint16(w.Left)) | uint32(uint16(y))<<16) // a COORD, by value
		if ok, _, _ := procReadConsoleOutputCharacterW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), at, uintptr(unsafe.Pointer(&n))); ok == 0 {
			return screen{}
		}
		s.lines = append(s.lines, strings.TrimRight(string(utf16.Decode(buf[:n])), " "))
	}
	return s
}

// consoleTitle is the title of the console this process is attached to.
func consoleTitle() (string, bool) {
	buf := make([]uint16, 1024)
	n, _, _ := procGetConsoleTitleW.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return "", false
	}
	return windows.UTF16ToString(buf[:n]), true
}

func setConsoleTitle(title string) {
	p, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return
	}
	_, _, _ = procSetConsoleTitleW.Call(uintptr(unsafe.Pointer(p)))
}

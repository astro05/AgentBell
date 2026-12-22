// SPDX-License-Identifier: MIT

package phone

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/astro05/AgentBell/internal/cli"

	"golang.org/x/sys/windows"
)

// The window of Windows (D10): a small window of user32's own controls, a read-only field with
// the Channel name, the steps, a line for what just happened, and three buttons. No toolkit, no
// cgo.

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	pRegisterClassEx    = user32.NewProc("RegisterClassExW")
	pCreateWindowEx     = user32.NewProc("CreateWindowExW")
	pDefWindowProc      = user32.NewProc("DefWindowProcW")
	pDestroyWindow      = user32.NewProc("DestroyWindow")
	pGetMessage         = user32.NewProc("GetMessageW")
	pIsDialogMessage    = user32.NewProc("IsDialogMessageW")
	pTranslateMessage   = user32.NewProc("TranslateMessage")
	pDispatchMessage    = user32.NewProc("DispatchMessageW")
	pSendMessage        = user32.NewProc("SendMessageW")
	pSetWindowText      = user32.NewProc("SetWindowTextW")
	pShowWindow         = user32.NewProc("ShowWindow")
	pSetForeground      = user32.NewProc("SetForegroundWindow")
	pSetFocus           = user32.NewProc("SetFocus")
	pAdjustWindowRectEx = user32.NewProc("AdjustWindowRectEx")
	pGetSystemMetrics   = user32.NewProc("GetSystemMetrics")
	pLoadCursor         = user32.NewProc("LoadCursorW")
	pMessageBox         = user32.NewProc("MessageBoxW")
	pGetDpiForSystem    = user32.NewProc("GetDpiForSystem")
	pSetDpiAwareness    = user32.NewProc("SetProcessDpiAwarenessContext")
	pOpenClipboard      = user32.NewProc("OpenClipboard")
	pEmptyClipboard     = user32.NewProc("EmptyClipboard")
	pSetClipboardData   = user32.NewProc("SetClipboardData")
	pCloseClipboard     = user32.NewProc("CloseClipboard")
	pCreateFont         = gdi32.NewProc("CreateFontW")
	pDeleteObject       = gdi32.NewProc("DeleteObject")
	pGetModuleHandle    = kernel32.NewProc("GetModuleHandleW")
	pGlobalAlloc        = kernel32.NewProc("GlobalAlloc")
	pGlobalLock         = kernel32.NewProc("GlobalLock")
	pGlobalUnlock       = kernel32.NewProc("GlobalUnlock")
	pGlobalFree         = kernel32.NewProc("GlobalFree")
	pMoveMemory         = kernel32.NewProc("RtlMoveMemory")
	pCreateActCtx       = kernel32.NewProc("CreateActCtxW")
	pActivateActCtx     = kernel32.NewProc("ActivateActCtx")
)

// What user32 and gdi32 call these.
const (
	wsCaption    = 0x00C00000
	wsSysMenu    = 0x00080000
	wsChild      = 0x40000000
	wsVisible    = 0x10000000
	wsTabStop    = 0x00010000
	wsExClient   = 0x00000200 // a sunken edge, as a text field has
	wsExTopmost  = 0x00000008
	esCenter     = 0x0001
	esReadOnly   = 0x0800
	ssNoPrefix   = 0x0080 // an & in the text is an &, not an underline
	bsDefault    = 0x0001
	wmClose      = 0x0010
	wmSetFont    = 0x0030
	wmCommand    = 0x0111
	emSetSel     = 0x00B1
	swShow       = 5
	smCxScreen   = 0
	smCyScreen   = 1
	idcArrow     = 32512
	colorBtnFace = 15
	mbYesNo      = 0x0004
	mbQuestion   = 0x0020
	mbSecond     = 0x0100 // No is the default button
	idYes        = 6
	idCancel     = 2 // what Esc sends, through IsDialogMessage
	cfUnicode    = 13
	gmemMoveable = 0x0002
	fwNormal     = 400
	fwSemiBold   = 600
	defaultSet   = 1
	clearType    = 5
	baseDPI      = 96
	pointsInch   = 72
	// DPI_AWARENESS_CONTEXT_SYSTEM_AWARE (-2): the window is drawn for the screen's scale.
	systemAware = ^uintptr(1)

	// The buttons' IDs.
	idCopy = 101
	idNew  = 102

	// The window, in pixels at 100%.
	clientWidth  = 500
	clientHeight = 252
	margin       = 18
	buttonHeight = 30
	buttonWidth  = 96
	newWidth     = 116
	gap          = 8
	labelTop     = 14
	lineHeight   = 18
	nameTop      = 36
	nameHeight   = 36
	stepsTop     = 84
	stepsHeight  = 92
	noteTop      = 180
	buttonsTop   = 206
	textPoints   = 9
	namePoints   = 15
)

type wndClassEx struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     windows.Handle
	HIcon         windows.Handle
	HCursor       windows.Handle
	HbrBackground windows.Handle
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       windows.Handle
}

type point struct{ X, Y int32 }

type msg struct {
	HWnd    windows.HWND
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	_       uint32
}

type rect struct{ Left, Top, Right, Bottom int32 }

// actCtx is ACTCTXW: which side-by-side assemblies a thread's windows use.
type actCtx struct {
	CbSize                uint32
	Flags                 uint32
	Source                *uint16
	ProcessorArchitecture uint16
	LangID                uint16
	AssemblyDirectory     *uint16
	ResourceName          uintptr
	ApplicationName       *uint16
	Module                windows.Handle
}

// winDialog is the window. It lives on one thread, the one of its first Show.
type winDialog struct {
	hwnd, name, steps, note uintptr
	fonts                   []uintptr
	scale                   func(int) int
	action                  Action
}

// The window the window procedure works for: one a process.
var (
	shown     *winDialog
	wndProcCB = sync.OnceValue(func() uintptr { return syscall.NewCallback(wndProc) })
)

// osDialog is the window of Windows.
func osDialog(cli.Env) (Dialog, error) { return &winDialog{}, nil }

func (d *winDialog) Show(text, name, note string) (Action, error) {
	if d.hwnd == 0 {
		if err := d.create(); err != nil {
			return ActionClose, err
		}
	}
	setText(d.name, name)
	setText(d.steps, strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", "\r\n"))
	setText(d.note, note)
	// Twice: a program started with a hidden window has its first ShowWindow answered with
	// that, whatever it asks for.
	_, _, _ = pShowWindow.Call(d.hwnd, swShow)
	_, _, _ = pShowWindow.Call(d.hwnd, swShow)
	_, _, _ = pSetForeground.Call(d.hwnd)

	d.action = ""
	var m msg
	for d.action == "" {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 { // WM_QUIT, or the window is gone
			d.action = ActionClose
			break
		}
		// IsDialogMessage gives the window a dialog's keys: Tab, Enter on a button, Esc.
		if handled, _, _ := pIsDialogMessage.Call(d.hwnd, uintptr(unsafe.Pointer(&m))); handled == 0 {
			_, _, _ = pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			_, _, _ = pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
	}
	if d.action == ActionClose {
		d.destroy()
	}
	return d.action, nil
}

func (d *winDialog) Confirm(question string) (bool, error) {
	title, _ := windows.UTF16PtrFromString(WindowTitle)
	text, err := windows.UTF16PtrFromString(question)
	if err != nil {
		return false, err
	}
	answer, _, _ := pMessageBox.Call(d.hwnd, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), mbYesNo|mbQuestion|mbSecond)
	return answer == idYes, nil
}

// create makes the window and its controls.
func (d *winDialog) create() error {
	runtime.LockOSThread() // the window and its messages belong to this thread, to the end
	if pSetDpiAwareness.Find() == nil {
		_, _, _ = pSetDpiAwareness.Call(systemAware)
	}
	dpi := uintptr(baseDPI)
	if pGetDpiForSystem.Find() == nil {
		if v, _, _ := pGetDpiForSystem.Call(); v != 0 {
			dpi = v
		}
	}
	d.scale = func(px int) int { return px * int(dpi) / baseDPI }
	themed()

	instance, _, _ := pGetModuleHandle.Call(0)
	className, _ := windows.UTF16PtrFromString("AgentBellPhone")
	cursor, _, _ := pLoadCursor.Call(0, idcArrow)
	wc := wndClassEx{
		LpfnWndProc:   wndProcCB(),
		HInstance:     windows.Handle(instance),
		HCursor:       windows.Handle(cursor),
		HbrBackground: windows.Handle(colorBtnFace + 1),
		LpszClassName: className,
	}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	if r, _, err := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 && !errors.Is(err, windows.ERROR_CLASS_ALREADY_EXISTS) {
		return err
	}
	// The window's size for the client area wanted, in the middle of the screen.
	const style = wsCaption | wsSysMenu
	frame := rect{0, 0, int32(d.scale(clientWidth)), int32(d.scale(clientHeight))}
	_, _, _ = pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&frame)), style, 0, wsExTopmost)
	width, height := uintptr(frame.Right-frame.Left), uintptr(frame.Bottom-frame.Top)
	screenW, _, _ := pGetSystemMetrics.Call(smCxScreen)
	screenH, _, _ := pGetSystemMetrics.Call(smCyScreen)
	left, top := (screenW-width)/2, (screenH-height)/2 // the middle
	title, _ := windows.UTF16PtrFromString(WindowTitle)
	hwnd, _, err := pCreateWindowEx.Call(wsExTopmost, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(title)),
		style, left, top, width, height, 0, 0, instance, 0)
	if hwnd == 0 {
		return err
	}
	d.hwnd = hwnd
	shown = d

	text := d.font(textPoints, fwNormal, "Segoe UI")
	big := d.font(namePoints, fwSemiBold, "Consolas")
	inner := clientWidth - 2*margin // a margin on each side
	d.control("STATIC", labelName, ssNoPrefix, 0, margin, labelTop, inner, lineHeight, 0, text)
	d.name = d.control("EDIT", "", esCenter|esReadOnly|wsTabStop, wsExClient, margin, nameTop, inner, nameHeight, 0, big)
	d.steps = d.control("STATIC", "", ssNoPrefix, 0, margin, stepsTop, inner, stepsHeight, 0, text)
	d.note = d.control("STATIC", "", ssNoPrefix, 0, margin, noteTop, inner, lineHeight, 0, text)
	first := d.control("BUTTON", ButtonCopy, wsTabStop|bsDefault, 0, margin, buttonsTop, buttonWidth, buttonHeight, idCopy, text)
	d.control("BUTTON", ButtonNew, wsTabStop, 0, margin+buttonWidth+gap, buttonsTop, newWidth, buttonHeight, idNew, text)
	d.control("BUTTON", ButtonClose, wsTabStop, 0, clientWidth-margin-buttonWidth, buttonsTop, buttonWidth, buttonHeight, idCancel, text)
	_, _, _ = pSetFocus.Call(first)
	return nil
}

// control makes one child of the window, placed in pixels at 100%.
func (d *winDialog) control(class, text string, style, exStyle uintptr, x, y, w, h int, id, font uintptr) uintptr {
	className, _ := windows.UTF16PtrFromString(class)
	label, _ := windows.UTF16PtrFromString(text)
	hwnd, _, _ := pCreateWindowEx.Call(exStyle, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(label)),
		wsChild|wsVisible|style, uintptr(d.scale(x)), uintptr(d.scale(y)), uintptr(d.scale(w)), uintptr(d.scale(h)),
		d.hwnd, id, 0, 0)
	if hwnd != 0 && font != 0 {
		_, _, _ = pSendMessage.Call(hwnd, wmSetFont, font, 1)
	}
	return hwnd
}

// font makes a font of the size in points, for the screen's scale.
func (d *winDialog) font(points, weight int, face string) uintptr {
	name, _ := windows.UTF16PtrFromString(face)
	height := -d.scale(points * baseDPI / pointsInch)
	font, _, _ := pCreateFont.Call(uintptr(int32(height)), 0, 0, 0, uintptr(weight), 0, 0, 0, defaultSet, 0, 0, clearType, 0,
		uintptr(unsafe.Pointer(name)))
	if font != 0 {
		d.fonts = append(d.fonts, font)
	}
	return font
}

func (d *winDialog) destroy() {
	if d.hwnd != 0 {
		_, _, _ = pDestroyWindow.Call(d.hwnd)
	}
	for _, font := range d.fonts {
		_, _, _ = pDeleteObject.Call(font)
	}
	d.hwnd, d.fonts, shown = 0, nil, nil
}

// wndProc is the window's procedure: a button or the close box picks the action.
func wndProc(hwnd, message, wParam, lParam uintptr) uintptr {
	// message is a UINT: Windows sets only the register's low 32 bits, the rest is leftovers.
	message = uintptr(uint32(message))
	d := shown
	if d != nil && hwnd == d.hwnd {
		switch message {
		case wmClose:
			d.action = ActionClose // Show destroys the window
			return 0
		case wmCommand:
			// The low word is the control's ID, the high word what it reports: 0 is a click.
			if id, code := uint16(wParam), uint16(wParam>>16); code == 0 {
				switch id {
				case idCopy:
					d.action = ActionCopy
				case idNew:
					d.action = ActionNew
				case idCancel:
					d.action = ActionClose
				}
			}
			return 0
		}
	}
	r, _, _ := pDefWindowProc.Call(hwnd, message, wParam, lParam)
	return r
}

func setText(hwnd uintptr, text string) {
	if p, err := windows.UTF16PtrFromString(text); err == nil && hwnd != 0 {
		_, _, _ = pSetWindowText.Call(hwnd, uintptr(unsafe.Pointer(p)))
		_, _, _ = pSendMessage.Call(hwnd, emSetSel, ^uintptr(0), 0) // nothing selected
	}
}

// themed makes the buttons and the field look like those of this Windows and not of Windows
// 95: the program has no manifest, so it asks for the newer controls here, through the one
// shell32.dll carries. Where that fails the window works with the old look.
func themed() {
	const (
		directoryValid = 0x004
		resourceValid  = 0x008
		shellManifest  = 124
	)
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return
	}
	source, _ := windows.UTF16PtrFromString(dir + `\shell32.dll`)
	directory, _ := windows.UTF16PtrFromString(dir)
	ctx := actCtx{Flags: directoryValid | resourceValid, Source: source, AssemblyDirectory: directory, ResourceName: shellManifest}
	ctx.CbSize = uint32(unsafe.Sizeof(ctx))
	handle, _, _ := pCreateActCtx.Call(uintptr(unsafe.Pointer(&ctx)))
	if handle == uintptr(windows.InvalidHandle) {
		return
	}
	var cookie uintptr
	_, _, _ = pActivateActCtx.Call(handle, uintptr(unsafe.Pointer(&cookie)))
}

// osCopy puts text on the clipboard.
func osCopy(_ context.Context, text string) error {
	utf16, err := windows.UTF16FromString(text)
	if err != nil {
		return err
	}
	runtime.LockOSThread() // the clipboard is opened and closed by one thread
	defer runtime.UnlockOSThread()
	owner := uintptr(0)
	if shown != nil {
		owner = shown.hwnd
	}
	if r, _, err := pOpenClipboard.Call(owner); r == 0 {
		return err
	}
	defer func() { _, _, _ = pCloseClipboard.Call() }()
	_, _, _ = pEmptyClipboard.Call()
	size := uintptr(len(utf16)) * unsafe.Sizeof(utf16[0])
	memory, _, err := pGlobalAlloc.Call(gmemMoveable, size)
	if memory == 0 {
		return err
	}
	at, _, err := pGlobalLock.Call(memory)
	if at == 0 {
		_, _, _ = pGlobalFree.Call(memory)
		return err
	}
	_, _, _ = pMoveMemory.Call(at, uintptr(unsafe.Pointer(&utf16[0])), size)
	_, _, _ = pGlobalUnlock.Call(memory)
	if r, _, err := pSetClipboardData.Call(cfUnicode, memory); r == 0 {
		_, _, _ = pGlobalFree.Call(memory) // the clipboard owns the memory only once it took it
		return err
	}
	return nil
}

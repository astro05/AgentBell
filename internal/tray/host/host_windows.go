// SPDX-License-Identifier: MIT

package host

import (
	"context"
	"image"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// New returns the tray of this OS: the notification area.
func New() Host { return &winHost{} }

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	pShellNotifyIcon         = shell32.NewProc("Shell_NotifyIconW")
	pRegisterClassEx         = user32.NewProc("RegisterClassExW")
	pCreateWindowEx          = user32.NewProc("CreateWindowExW")
	pDefWindowProc           = user32.NewProc("DefWindowProcW")
	pDestroyWindow           = user32.NewProc("DestroyWindow")
	pGetMessage              = user32.NewProc("GetMessageW")
	pTranslateMessage        = user32.NewProc("TranslateMessage")
	pDispatchMessage         = user32.NewProc("DispatchMessageW")
	pPostMessage             = user32.NewProc("PostMessageW")
	pPostQuitMessage         = user32.NewProc("PostQuitMessage")
	pRegisterWindowMessage   = user32.NewProc("RegisterWindowMessageW")
	pCreatePopupMenu         = user32.NewProc("CreatePopupMenu")
	pAppendMenu              = user32.NewProc("AppendMenuW")
	pTrackPopupMenu          = user32.NewProc("TrackPopupMenu")
	pDestroyMenu             = user32.NewProc("DestroyMenu")
	pGetCursorPos            = user32.NewProc("GetCursorPos")
	pSetForegroundWindow     = user32.NewProc("SetForegroundWindow")
	pCreateIconIndirect      = user32.NewProc("CreateIconIndirect")
	pDestroyIcon             = user32.NewProc("DestroyIcon")
	pGetSystemMetrics        = user32.NewProc("GetSystemMetrics")
	pCreateDIBSection        = gdi32.NewProc("CreateDIBSection")
	pCreateBitmap            = gdi32.NewProc("CreateBitmap")
	pDeleteObject            = gdi32.NewProc("DeleteObject")
	pGetModuleHandle         = kernel32.NewProc("GetModuleHandleW")
	pAllowSetForegroundWindw = user32.NewProc("AllowSetForegroundWindow")
	pSetMenuInfo             = user32.NewProc("SetMenuInfo")
	pSetMenuItemInfo         = user32.NewProc("SetMenuItemInfoW")
	pGetMenuItemCount        = user32.NewProc("GetMenuItemCount")
	pSetDpiAwarenessContext  = user32.NewProc("SetProcessDpiAwarenessContext")
)

// The messages, flags and metrics used here.
const (
	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmNull          = 0x0000
	wmApp           = 0x8000
	wmTrayIcon      = wmApp + 1 // the icon's callback message
	wmShow          = wmApp + 2 // Show was called
	wmLButtonUp     = 0x0202
	wmRButtonUp     = 0x0205
	wmContextMenu   = 0x007B
	wmSettingChange = 0x001A

	nimAdd    = 0
	nimModify = 1
	nimDelete = 2

	nifMessage  = 0x01
	nifIcon     = 0x02
	nifTip      = 0x04
	nifShowTip  = 0x80
	mfString    = 0x0000
	mfGrayed    = 0x0001
	mfChecked   = 0x0008
	mfPopup     = 0x0010
	mfSeparator = 0x0800

	tpmReturnCmd   = 0x0100
	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020

	smCxSmIcon = 49

	mimStyle          = 0x00000010
	mnsCheckOrBmp     = 0x04000000 // a check mark and an item's image share one column
	miimBitmap        = 0x00000080
	perMonitorAwareV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)

	asfwAny = ^uintptr(0) // ASFW_ANY
)

type notifyIconData struct {
	CbSize           uint32
	HWnd             windows.HWND
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            windows.Handle
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GUIDItem         windows.GUID
	HBalloonIcon     windows.Handle
}

type menuInfo struct {
	CbSize          uint32
	FMask           uint32
	DwStyle         uint32
	CyMax           uint32
	HbrBack         windows.Handle
	DwContextHelpID uint32
	DwMenuData      uintptr
}

type menuItemInfo struct {
	CbSize        uint32
	FMask         uint32
	FType         uint32
	FState        uint32
	WID           uint32
	HSubMenu      windows.Handle
	HbmpChecked   windows.Handle
	HbmpUnchecked windows.Handle
	DwItemData    uintptr
	DwTypeData    *uint16
	Cch           uint32
	HbmpItem      windows.Handle
}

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

type msg struct {
	HWnd    windows.HWND
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	_       uint32
}

type point struct{ X, Y int32 }

type iconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  windows.Handle
	HbmColor windows.Handle
}

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

// winHost is the notification area icon. There is one per process: the window procedure finds
// it through current.
type winHost struct {
	mu      sync.Mutex
	look    Look
	ev      Events
	hwnd    windows.HWND
	icons   map[uint32]windows.Handle // the handle each icon shows, by uID: 1 the bell, 2.. the counts
	counts  int                       // how many count icons are in the notification area
	created uint32                    // the TaskbarCreated message: Explorer restarted, the icons must be added again
}

var (
	current   *winHost
	wndProcCB = syscall.NewCallback(wndProc)
)

func (h *winHost) Show(look Look) {
	h.mu.Lock()
	h.look = look
	hwnd := h.hwnd
	h.mu.Unlock()
	if hwnd != 0 {
		_, _, _ = pPostMessage.Call(uintptr(hwnd), wmShow, 0, 0)
	}
}

func (h *winHost) Run(ctx context.Context, look Look, ev Events, ready func()) error {
	runtime.LockOSThread() // the window and its messages belong to this thread
	defer runtime.UnlockOSThread()
	h.look, h.ev = look, ev
	current = h
	// Draw the icon and the menu for the screen's own scale, not a blurred 100% (D15).
	if pSetDpiAwarenessContext.Find() == nil {
		_, _, _ = pSetDpiAwarenessContext.Call(perMonitorAwareV2)
	}

	instance, _, _ := pGetModuleHandle.Call(0)
	className, _ := windows.UTF16PtrFromString("AgentBellTray")
	wc := wndClassEx{LpfnWndProc: wndProcCB, HInstance: windows.Handle(instance), LpszClassName: className}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	if r, _, err := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return &Unavailable{Reason: "the window class can't be registered: " + err.Error()}
	}
	title, _ := windows.UTF16PtrFromString("AgentBell")
	hwnd, _, err := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(title)),
		0, 0, 0, 0, 0, 0, 0, instance, 0)
	if hwnd == 0 {
		return &Unavailable{Reason: "the window can't be made: " + err.Error()}
	}
	h.mu.Lock()
	h.hwnd = windows.HWND(hwnd)
	h.mu.Unlock()
	created, _ := windows.UTF16PtrFromString("TaskbarCreated")
	r, _, _ := pRegisterWindowMessage.Call(uintptr(unsafe.Pointer(created)))
	h.created = uint32(r)

	// At login Explorer may not have its notification area yet: try for 10 s.
	var added bool
	for range 20 {
		if added = h.notify(true); added {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if !added {
		_, _, _ = pDestroyWindow.Call(hwnd)
		return &Unavailable{Reason: "the notification area refused the icon"}
	}
	ready()
	go promoteSoon(1, 2, 3, 4)

	stop := context.AfterFunc(ctx, func() { _, _, _ = pPostMessage.Call(hwnd, wmClose, 0, 0) })
	defer stop()
	var m msg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		_, _, _ = pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
	return nil
}

// notify adds (add) or updates the icons with the current look: the bell (uID 1), then a count
// icon per look.Counts (uIDs 2..), removing count icons the look no longer has. It reports
// whether the bell was shown.
func (h *winHost) notify(add bool) bool {
	h.mu.Lock()
	look := h.look
	h.mu.Unlock()
	size := smallIcon()
	img := look.Icon
	if look.Glyph != nil {
		light := lightTaskbar()
		img = func(size int) *image.NRGBA { return look.Glyph(size, light) }
	}
	ok := h.set(add, 1, img(size), look.Tooltip)
	if !ok {
		return false
	}
	// The notification area puts a new icon left of those it has, and then keeps each icon's
	// place: the last count gets uID 2 and is added first, the first count the highest uID, so
	// the counts read in their order, left to right, next to the bell.
	n := len(look.Counts)
	for i := n - 1; i >= 0; i-- {
		c, uid := look.Counts[i], uint32(2+n-1-i)
		if !h.set(add || i >= h.counts, uid, c.Icon(size), c.Tooltip) && !add {
			h.set(true, uid, c.Icon(size), c.Tooltip) // Explorer lost it: add it again
		}
	}
	for i := len(look.Counts); i < h.counts; i++ {
		h.drop(uint32(2 + i))
	}
	h.counts = len(look.Counts)
	return true
}

// set adds (add) or updates the icon uid with img and tip.
func (h *winHost) set(add bool, uid uint32, img *image.NRGBA, tip string) bool {
	op := uintptr(nimModify)
	if add {
		op = nimAdd
	}
	icon := hicon(img)
	nid := notifyIconData{HWnd: h.hwnd, UID: uid, UFlags: nifMessage | nifIcon | nifTip | nifShowTip, UCallbackMessage: wmTrayIcon, HIcon: icon}
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	t, _ := windows.UTF16FromString(tip)
	copy(nid.SzTip[:len(nid.SzTip)-1], t)
	r, _, _ := pShellNotifyIcon.Call(op, uintptr(unsafe.Pointer(&nid)))
	if r == 0 {
		if icon != 0 {
			_, _, _ = pDestroyIcon.Call(uintptr(icon))
		}
		return false
	}
	if h.icons == nil {
		h.icons = map[uint32]windows.Handle{}
	}
	if old := h.icons[uid]; old != 0 {
		_, _, _ = pDestroyIcon.Call(uintptr(old))
	}
	h.icons[uid] = icon
	return true
}

// drop removes the icon uid.
func (h *winHost) drop(uid uint32) {
	nid := notifyIconData{HWnd: h.hwnd, UID: uid}
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	_, _, _ = pShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	if old := h.icons[uid]; old != 0 {
		_, _, _ = pDestroyIcon.Call(uintptr(old))
		delete(h.icons, uid)
	}
}

func (h *winHost) remove() {
	for i := h.counts - 1; i >= 0; i-- {
		h.drop(uint32(2 + i))
	}
	h.counts = 0
	h.drop(1)
}

// lightTaskbar reports whether the taskbar is light (Settings › Personalization › Colors:
// Windows mode Light): the bell is drawn dark on it.
func lightTaskbar() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer func() { _ = k.Close() }()
	v, _, err := k.GetIntegerValue("SystemUsesLightTheme")
	return err == nil && v == 1
}

func wndProc(hwnd, message, wParam, lParam uintptr) uintptr {
	h := current
	switch {
	case h == nil:
	case message == wmTrayIcon:
		switch uint32(lParam) & 0xFFFF {
		case wmLButtonUp, wmRButtonUp, wmContextMenu:
			h.popup()
		}
		return 0
	case message == wmShow, message == wmSettingChange: // a new look, or the theme may have changed
		h.notify(false)
		return 0
	case h.created != 0 && uint32(message) == h.created:
		h.counts = 0
		h.notify(true)
		return 0
	case message == wmClose:
		h.remove()
		_, _, _ = pDestroyWindow.Call(hwnd)
		return 0
	case message == wmDestroy:
		_, _, _ = pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, message, wParam, lParam)
	return r
}

// popup shows the menu at the pointer and hands the chosen item to Clicked (D5: left and right
// click open the same menu).
func (h *winHost) popup() {
	if h.ev.Opening != nil {
		h.ev.Opening()
	}
	h.mu.Lock()
	items := h.look.Menu
	h.mu.Unlock()
	var bitmaps []uintptr
	menu := buildMenu(items, smallIcon(), &bitmaps)
	defer func() {
		for _, b := range bitmaps {
			_, _, _ = pDeleteObject.Call(b)
		}
	}()
	if menu == 0 {
		return
	}
	defer func() { _, _, _ = pDestroyMenu.Call(menu) }()
	var pt point
	_, _, _ = pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = pSetForegroundWindow.Call(uintptr(h.hwnd)) // else the menu doesn't close on a click elsewhere
	id, _, _ := pTrackPopupMenu.Call(menu, tpmReturnCmd|tpmRightButton|tpmBottomAlign, uintptr(pt.X), uintptr(pt.Y), 0, uintptr(h.hwnd), 0)
	_, _, _ = pPostMessage.Call(uintptr(h.hwnd), wmNull, 0, 0)
	if id != 0 && h.ev.Clicked != nil {
		// Go to may bring another window forward: the Tray is the foreground process now, and
		// lets the one it starts or calls take over.
		_, _, _ = pAllowSetForegroundWindw.Call(asfwAny)
		go h.ev.Clicked(int(id))
	}
}

// smallIcon is the size of a small icon on this screen, in pixels.
func smallIcon() int {
	if s, _, _ := pGetSystemMetrics.Call(smCxSmIcon); s > 0 {
		return int(s)
	}
	return 16
}

// buildMenu makes a popup menu of items, their images size pixels square; 0 when it can't. The
// images' bitmaps are added to bitmaps: the caller deletes them once the menu is gone.
func buildMenu(items []Item, size int, bitmaps *[]uintptr) uintptr {
	menu, _, _ := pCreatePopupMenu.Call()
	if menu == 0 {
		return 0
	}
	mi := menuInfo{FMask: mimStyle, DwStyle: mnsCheckOrBmp}
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	_, _, _ = pSetMenuInfo.Call(menu, uintptr(unsafe.Pointer(&mi)))
	for _, it := range items {
		if it.Separator {
			_, _, _ = pAppendMenu.Call(menu, mfSeparator, 0, 0)
			continue
		}
		label, _ := windows.UTF16PtrFromString(menuText(it.Label))
		flags := uintptr(mfString)
		if it.Disabled {
			flags |= mfGrayed
		}
		if it.Checkable && it.Checked {
			flags |= mfChecked
		}
		id := uintptr(it.ID)
		if len(it.Children) > 0 {
			sub := buildMenu(it.Children, size, bitmaps)
			if sub == 0 {
				continue
			}
			flags |= mfPopup
			id = sub
		}
		_, _, _ = pAppendMenu.Call(menu, flags, id, uintptr(unsafe.Pointer(label)))
		if it.Image != nil {
			if bmp := menuBitmap(it.Image(size)); bmp != 0 {
				*bitmaps = append(*bitmaps, bmp)
				n, _, _ := pGetMenuItemCount.Call(menu)
				mii := menuItemInfo{FMask: miimBitmap, HbmpItem: windows.Handle(bmp)}
				mii.CbSize = uint32(unsafe.Sizeof(mii))
				_, _, _ = pSetMenuItemInfo.Call(menu, n-1, 1, uintptr(unsafe.Pointer(&mii)))
			}
		}
	}
	return menu
}

// menuBitmap is img as a menu item's image: a 32-bit bitmap with premultiplied alpha, which
// menus blend onto their background; 0 when it can't be made.
func menuBitmap(img *image.NRGBA) uintptr {
	if img == nil || img.Bounds().Empty() {
		return 0
	}
	w, hgt := img.Bounds().Dx(), img.Bounds().Dy()
	bi := bitmapInfoHeader{BiWidth: int32(w), BiHeight: -int32(hgt), BiPlanes: 1, BiBitCount: 32}
	bi.BiSize = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	bmp, _, _ := pCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return 0
	}
	px := unsafe.Slice((*byte)(bits), w*hgt*4)
	for y := range hgt {
		for x := range w {
			c := img.NRGBAAt(x, y)
			i := (y*w + x) * 4
			a := uint32(c.A)
			px[i], px[i+1], px[i+2], px[i+3] = byte(uint32(c.B)*a/255), byte(uint32(c.G)*a/255), byte(uint32(c.R)*a/255), c.A
		}
	}
	return bmp
}

// menuText doubles "&", which a Windows menu would take for an accelerator.
func menuText(s string) string {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if r == '&' {
			out = append(out, '&')
		}
		out = append(out, r)
	}
	return string(out)
}

// hicon makes an icon handle of img: a 32-bit colour bitmap with its alpha, and an empty mask.
func hicon(img *image.NRGBA) windows.Handle {
	if img == nil {
		return 0
	}
	w, hgt := img.Bounds().Dx(), img.Bounds().Dy()
	bi := bitmapInfoHeader{BiWidth: int32(w), BiHeight: -int32(hgt), BiPlanes: 1, BiBitCount: 32}
	bi.BiSize = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	color, _, _ := pCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if color == 0 || bits == nil {
		return 0
	}
	defer func() { _, _, _ = pDeleteObject.Call(color) }()
	px := unsafe.Slice((*byte)(bits), w*hgt*4)
	for y := range hgt {
		for x := range w {
			c := img.NRGBAAt(x, y)
			i := (y*w + x) * 4
			px[i], px[i+1], px[i+2], px[i+3] = c.B, c.G, c.R, c.A
		}
	}
	mask, _, _ := pCreateBitmap.Call(uintptr(w), uintptr(hgt), 1, 1, 0)
	if mask == 0 {
		return 0
	}
	defer func() { _, _, _ = pDeleteObject.Call(mask) }()
	info := iconInfo{FIcon: 1, HbmMask: windows.Handle(mask), HbmColor: windows.Handle(color)}
	icon, _, _ := pCreateIconIndirect.Call(uintptr(unsafe.Pointer(&info)))
	return windows.Handle(icon)
}

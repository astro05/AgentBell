// SPDX-License-Identifier: MIT

package host

import (
	"image"
	"math"
	"slices"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The taskbar strip (SPEC-Tray-001 D16): a layered window owned by the taskbar, so it stays just
// above it, placed left of the notification area and kept there by a 1-second timer.

var (
	pFindWindow                 = user32.NewProc("FindWindowW")
	pFindWindowEx               = user32.NewProc("FindWindowExW")
	pGetWindowRect              = user32.NewProc("GetWindowRect")
	pGetForegroundWindow        = user32.NewProc("GetForegroundWindow")
	pMonitorFromWindow          = user32.NewProc("MonitorFromWindow")
	pGetMonitorInfo             = user32.NewProc("GetMonitorInfoW")
	pGetDpiForWindow            = user32.NewProc("GetDpiForWindow")
	pShowWindow                 = user32.NewProc("ShowWindow")
	pSetTimer                   = user32.NewProc("SetTimer")
	pKillTimer                  = user32.NewProc("KillTimer")
	pSystemParametersInfo       = user32.NewProc("SystemParametersInfoW")
	pUpdateLayeredWindow        = user32.NewProc("UpdateLayeredWindow")
	pTrackMouseEvent            = user32.NewProc("TrackMouseEvent")
	pGetDC                      = user32.NewProc("GetDC")
	pReleaseDC                  = user32.NewProc("ReleaseDC")
	pGetClassName               = user32.NewProc("GetClassNameW")
	pIsWindowVisible            = user32.NewProc("IsWindowVisible")
	pGetWindow                  = user32.NewProc("GetWindow")
	pGetWindowThreadProcessId   = user32.NewProc("GetWindowThreadProcessId")
	pSetWinEventHook            = user32.NewProc("SetWinEventHook")
	pUnhookWinEvent             = user32.NewProc("UnhookWinEvent")
	pSHAppBarMessage            = shell32.NewProc("SHAppBarMessage")
	ole32                       = windows.NewLazySystemDLL("ole32.dll")
	oleacc                      = windows.NewLazySystemDLL("oleacc.dll")
	pCoInitializeEx             = ole32.NewProc("CoInitializeEx")
	pCoUninitialize             = ole32.NewProc("CoUninitialize")
	pAccessibleObjectFromWindow = oleacc.NewProc("AccessibleObjectFromWindow")
	pCreateCompatibleDC         = gdi32.NewProc("CreateCompatibleDC")
	pDeleteDC                   = gdi32.NewProc("DeleteDC")
	pSelectObject               = gdi32.NewProc("SelectObject")
	pCreateFont                 = gdi32.NewProc("CreateFontW")
	pGetTextExtent              = gdi32.NewProc("GetTextExtentPoint32W")
	pGetTextFace                = gdi32.NewProc("GetTextFaceW")
	pSetTextColor               = gdi32.NewProc("SetTextColor")
	pSetBkMode                  = gdi32.NewProc("SetBkMode")
	pTextOut                    = gdi32.NewProc("TextOutW")
)

const (
	wsPopup         = 0x80000000
	wsExLayered     = 0x00080000
	wsExToolWindow  = 0x00000080
	wsExNoActivate  = 0x08000000
	wmTimer         = 0x0113
	wmMouseMove     = 0x0200
	wmMouseLeave    = 0x02A3
	wmMouseActivate = 0x0021
	maNoActivate    = 3
	tmeLeave        = 0x02
	swHide          = 0
	swShowNA        = 8
	ulwAlpha        = 0x02
	acSrcAlpha      = 0x01
	monitorNearest  = 2
	stripTimer      = 1
	revealTimer     = 2      // a frame of the reveal (D16)
	revealFrame     = 10     // ms between the reveal's frames: Windows rounds it up to its tick
	spiGetAnim      = 0x1042 // SPI_GETCLIENTAREAANIMATION
	fwSemibold      = 600
	fwNormal        = 400
	quality         = 4 // ANTIALIASED_QUALITY: grey edges, which make an alpha mask
	gwHwndNext      = 2
	evLocChange     = 0x800B // EVENT_OBJECT_LOCATIONCHANGE
	winEvOutOfCtx   = 0x0000 // WINEVENT_OUTOFCONTEXT
	wmStripSync     = wmApp + 3
	abmGetState     = 0x00000004 // ABM_GETSTATE
	absAutoHide     = 0x00000001 // ABS_AUTOHIDE
)

type appBarData struct {
	CbSize           uint32
	HWnd             windows.HWND
	UCallbackMessage uint32
	UEdge            uint32
	Rc               rectW
	LParam           uintptr
}

type rectW struct{ L, T, R, B int32 }

func (r rectW) box() box { return box{int(r.L), int(r.T), int(r.R), int(r.B)} }

type monitorInfo struct {
	CbSize    uint32
	RcMonitor rectW
	RcWork    rectW
	DwFlags   uint32
}

type trackMouse struct {
	CbSize      uint32
	DwFlags     uint32
	HwndTrack   windows.HWND
	DwHoverTime uint32
}

type blendFunction struct{ Op, Flags, Alpha, Format byte }

type sizeW struct{ CX, CY int32 }

// strip is the taskbar strip's window and what it shows.
type strip struct {
	hwnd    windows.HWND
	owner   uintptr // the taskbar it was made for
	hook    uintptr // WinEventHook tracking taskbar auto-hide movement immediately
	counts  []Count
	hover   bool
	visible bool
	drawn   string // what is drawn, to skip a redraw that changes nothing
	img     *image.NRGBA
	onTB    bool      // the taskbar was on its monitor at the last update
	reveal  time.Time // when the strip began to slide in; zero when it isn't
	btnList box       // the task list the cached button edge was read for
	btnR    int       // the rightmost task button's right edge (Windows 10), read through MSAA
	btnOK   bool
	btnAt   time.Time
}

var (
	stripClass   *uint16 // registered once
	winEventProc uintptr // winEventCB, registered once
	activeStrip  *strip
)

func init() { winEventProc = syscall.NewCallback(winEventCB) }

// winEventCB posts a sync message whenever Explorer moves or resizes the taskbar (auto-hide).
func winEventCB(_, event, hwnd, idObject, idChild, _, _ uintptr) uintptr {
	s := activeStrip
	if s != nil && event == evLocChange && hwnd == s.owner && idObject == 0 && idChild == 0 && s.hwnd != 0 {
		_, _, _ = pPostMessage.Call(uintptr(s.hwnd), wmStripSync, 0, 0)
	}
	return 0
}

// ensure makes the strip's window for the taskbar of now; nothing when there is none.
func (s *strip) ensure(instance uintptr) {
	taskbar := findWindow("Shell_TrayWnd")
	if s.hwnd != 0 && s.owner == taskbar {
		return
	}
	s.destroy()
	if taskbar == 0 {
		return
	}
	if stripClass == nil {
		name, _ := windows.UTF16PtrFromString("AgentBellStrip")
		wc := wndClassEx{LpfnWndProc: wndProcCB, HInstance: windows.Handle(instance), LpszClassName: name}
		wc.CbSize = uint32(unsafe.Sizeof(wc))
		if r, _, _ := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
			return
		}
		stripClass = name
	}
	title, _ := windows.UTF16PtrFromString("AgentBell")
	hwnd, _, _ := pCreateWindowEx.Call(wsExLayered|wsExToolWindow|wsExNoActivate, uintptr(unsafe.Pointer(stripClass)),
		uintptr(unsafe.Pointer(title)), wsPopup, 0, 0, 0, 0, taskbar, 0, instance, 0)
	if hwnd == 0 {
		return
	}
	s.hwnd, s.owner, s.visible, s.drawn = windows.HWND(hwnd), taskbar, false, ""
	activeStrip = s
	if pSetWinEventHook.Find() == nil {
		var pid uint32
		if tid, _, _ := pGetWindowThreadProcessId.Call(taskbar, uintptr(unsafe.Pointer(&pid))); tid != 0 && pid != 0 {
			h, _, _ := pSetWinEventHook.Call(evLocChange, evLocChange, 0, winEventProc, uintptr(pid), tid, winEvOutOfCtx)
			s.hook = h
		}
	}
	_, _, _ = pSetTimer.Call(hwnd, stripTimer, 1000, 0)
}

func (s *strip) destroy() {
	if s.hook != 0 {
		_, _, _ = pUnhookWinEvent.Call(s.hook)
		s.hook = 0
	}
	if activeStrip == s {
		activeStrip = nil
	}
	if s.hwnd != 0 {
		_, _, _ = pDestroyWindow.Call(uintptr(s.hwnd))
	}
	s.hwnd, s.owner, s.visible, s.onTB, s.reveal, s.btnAt = 0, 0, false, false, time.Time{}, time.Time{}
}

// update places and draws the strip where the taskbar is now, or hides it (D16): no taskbar,
// a taskbar that isn't horizontal, no room, a full-screen window in front, or no counts.
func (s *strip) update() {
	if s.hwnd == 0 {
		return
	}
	taskbar := findWindow("Shell_TrayWnd")
	if taskbar == 0 || taskbar != s.owner || len(s.counts) == 0 {
		s.hide()
		return
	}
	tb := windowBox(taskbar)
	mon := monitorBox(taskbar)
	if !stripVisibleOnMonitor(tb, mon) {
		s.onTB = false
		s.endReveal()
		s.hide()
		return
	}
	// Windows 11's auto-hide moves the taskbar onto the screen in one step, then slides its
	// content in: the strip slides in with it. Windows 10 slides the window itself, and the strip
	// follows each move.
	if !s.onTB && inside(tb, mon) && animations() {
		s.reveal = time.Now()
		_, _, _ = pSetTimer.Call(uintptr(s.hwnd), revealTimer, revealFrame, 0)
	}
	s.onTB = true
	// An auto-hidden taskbar only slides onto the monitor when the user reveals it, so show the
	// strip immediately even if a fullscreen window (such as RDP) still holds foreground.
	if !taskbarAutoHidden() && fullScreenInFront(taskbar) {
		s.hide()
		return
	}
	notify := windowBox(findChild(taskbar, "TrayNotifyWnd"))
	if dc2 := findChild(taskbar, "DynamicContent2"); dc2 != 0 && isWindowVisible(dc2) {
		notify = avoidRightWidget(notify, windowBox(dc2))
	}
	taskList := findChild(findChild(findChild(taskbar, "ReBarWindow32"), "MSTaskSwWClass"), "MSTaskListWClass")
	tasks := windowBox(taskList)
	scale := 1.0
	if pGetDpiForWindow.Find() == nil {
		if dpi, _, _ := pGetDpiForWindow.Call(taskbar); dpi > 0 {
			scale = float64(dpi) / 96
		}
	}
	margin := max(2, int(math.Round(4*scale)))
	maxH := tb.h() - margin
	if maxH < minStripH {
		s.hide()
		return
	}
	if tasks.w() > 0 && tasks.R >= notify.L-margin {
		// On Windows 10 MSTaskListWClass spans the whole gap up to TrayNotifyWnd; read the
		// rightmost visible task button via MSAA so the strip can sit in the empty space.
		if r, ok := s.taskButtonEdge(taskList, tasks); ok {
			tasks.R = r
		}
	}
	look := stripLook{counts: s.counts, scale: scale, maxH: maxH, light: lightTaskbar(), hover: s.hover, label: true}
	img := s.draw(look)
	x, y, ok := placeStrip(tb, notify, tasks, img.Bounds().Dx(), img.Bounds().Dy(), margin)
	if !ok { // without the word, then not at all
		look.label = false
		img = s.draw(look)
		if x, y, ok = placeStrip(tb, notify, tasks, img.Bounds().Dx(), img.Bounds().Dy(), margin); !ok {
			s.hide()
			return
		}
	}
	p := 1.0
	if !s.reveal.IsZero() {
		if p = float64(time.Since(s.reveal)) / float64(revealTime); p >= 1 {
			s.endReveal()
		}
	}
	r, srcY, alpha, ok := stripFrame(x, y, img.Bounds().Dx(), img.Bounds().Dy(), mon, tb.h(), tb.T+tb.h()/2 > mon.T+mon.h()/2, p)
	if !ok {
		s.hide()
		return
	}
	layered(s.hwnd, img, r, srcY, alpha)
	if !s.visible {
		_, _, _ = pShowWindow.Call(uintptr(s.hwnd), swShowNA)
		s.visible = true
	}
}

// draw is drawStrip with Windows' own font, drawn again only when look changed.
func (s *strip) draw(l stripLook) *image.NRGBA {
	key := stripKey(l)
	if key != s.drawn || s.img == nil {
		s.img, s.drawn = drawStrip(l, gdiText), key
	}
	return s.img
}

func stripKey(l stripLook) string {
	b := []byte{byte(l.scale * 32), byte(l.maxH), boolByte(l.light), boolByte(l.hover), boolByte(l.label)}
	for _, c := range l.counts {
		b = append(b, c.State...)
		b = append(b, byte(c.N), '|')
	}
	return string(b)
}

func boolByte(v bool) byte {
	if v {
		return 1
	}
	return 0
}

// endReveal stops the reveal's frames.
func (s *strip) endReveal() {
	if !s.reveal.IsZero() {
		_, _, _ = pKillTimer.Call(uintptr(s.hwnd), revealTimer)
		s.reveal = time.Time{}
	}
}

// taskButtonEdge is rightmostTaskButton, read again only when the task list changed size or a
// second has passed: MSAA asks Explorer, and Windows 10's sliding taskbar moves every frame.
func (s *strip) taskButtonEdge(taskList uintptr, tasks box) (int, bool) {
	key := box{tasks.L, 0, tasks.R, tasks.h()}
	if key != s.btnList || time.Since(s.btnAt) > time.Second {
		s.btnR, s.btnOK = rightmostTaskButton(taskList)
		s.btnList, s.btnAt = key, time.Now()
	}
	return s.btnR, s.btnOK
}

// animations reports whether Windows animates its controls (Settings › Accessibility › Visual
// effects › Animation effects): without them the taskbar appears at once, and so does the strip.
func animations() bool {
	var on int32 = 1
	if r, _, _ := pSystemParametersInfo.Call(spiGetAnim, 0, uintptr(unsafe.Pointer(&on)), 0); r == 0 {
		return true
	}
	return on != 0
}

// inside reports whether b lies wholly within outer.
func inside(b, outer box) bool {
	return b.L >= outer.L && b.T >= outer.T && b.R <= outer.R && b.B <= outer.B
}

func (s *strip) hide() {
	if s.visible {
		_, _, _ = pShowWindow.Call(uintptr(s.hwnd), swHide)
		s.visible = false
	}
}

// mouse handles the strip's mouse messages; it reports whether the message was one.
func (s *strip) mouse(h *winHost, message uintptr) bool {
	switch message {
	case wmMouseMove:
		if !s.hover {
			s.hover = true
			tme := trackMouse{DwFlags: tmeLeave, HwndTrack: s.hwnd}
			tme.CbSize = uint32(unsafe.Sizeof(tme))
			_, _, _ = pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			s.update()
		}
	case wmMouseLeave:
		s.hover = false
		s.update()
	case wmLButtonUp, wmRButtonUp:
		h.popup()
	default:
		return false
	}
	return true
}

// layered shows img's rows from srcY as the window's pixels in r, at opacity alpha: premultiplied
// BGRA, blended by per-pixel alpha.
func layered(hwnd windows.HWND, img *image.NRGBA, r box, srcY int, alpha byte) {
	screen, _, _ := pGetDC.Call(0)
	defer func() { _, _, _ = pReleaseDC.Call(0, screen) }()
	dc, _, _ := pCreateCompatibleDC.Call(screen)
	if dc == 0 {
		return
	}
	defer func() { _, _, _ = pDeleteDC.Call(dc) }()
	bmp := menuBitmap(img) // premultiplied, as UpdateLayeredWindow wants
	if bmp == 0 {
		return
	}
	defer func() { _, _, _ = pDeleteObject.Call(bmp) }()
	old, _, _ := pSelectObject.Call(dc, bmp)
	defer func() { _, _, _ = pSelectObject.Call(dc, old) }()
	pos := point{int32(r.L), int32(r.T)}
	size := sizeW{int32(r.w()), int32(r.h())}
	src := point{0, int32(srcY)}
	blend := blendFunction{Alpha: alpha, Format: acSrcAlpha}
	_, _, _ = pUpdateLayeredWindow.Call(uintptr(hwnd), screen, uintptr(unsafe.Pointer(&pos)), uintptr(unsafe.Pointer(&size)),
		dc, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha)
}

// gdiText draws s in Segoe UI Variable (Segoe UI where there is none), px pixels high, white on
// black with grey edges, and keeps the grey as the mask.
func gdiText(s string, px int, bold bool) *image.Alpha {
	dc, _, _ := pCreateCompatibleDC.Call(0)
	if dc == 0 {
		return image.NewAlpha(image.Rect(0, 0, 0, 0))
	}
	defer func() { _, _, _ = pDeleteDC.Call(dc) }()
	weight := uintptr(fwNormal)
	if bold {
		weight = fwSemibold
	}
	font := makeFont(dc, px, weight)
	defer func() { _, _, _ = pDeleteObject.Call(font) }()
	oldFont, _, _ := pSelectObject.Call(dc, font)
	defer func() { _, _, _ = pSelectObject.Call(dc, oldFont) }()
	text, _ := windows.UTF16FromString(s)
	n := uintptr(len(text) - 1)
	var size sizeW
	_, _, _ = pGetTextExtent.Call(dc, uintptr(unsafe.Pointer(&text[0])), n, uintptr(unsafe.Pointer(&size)))
	w, h := int(size.CX), int(size.CY)
	if w <= 0 || h <= 0 {
		return image.NewAlpha(image.Rect(0, 0, 0, 0))
	}
	bi := bitmapInfoHeader{BiWidth: int32(w), BiHeight: -int32(h), BiPlanes: 1, BiBitCount: 32}
	bi.BiSize = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	bmp, _, _ := pCreateDIBSection.Call(dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return image.NewAlpha(image.Rect(0, 0, 0, 0))
	}
	defer func() { _, _, _ = pDeleteObject.Call(bmp) }()
	oldBmp, _, _ := pSelectObject.Call(dc, bmp)
	defer func() { _, _, _ = pSelectObject.Call(dc, oldBmp) }()
	_, _, _ = pSetTextColor.Call(dc, 0xFFFFFF)
	_, _, _ = pSetBkMode.Call(dc, 1) // TRANSPARENT
	_, _, _ = pTextOut.Call(dc, 0, 0, uintptr(unsafe.Pointer(&text[0])), n)
	px4 := unsafe.Slice((*byte)(bits), w*h*4)
	mask := image.NewAlpha(image.Rect(0, 0, w, h))
	for i := range w * h {
		mask.Pix[i] = px4[i*4+1] // green: grey edges are the same in every channel
	}
	return mask
}

// makeFont is Segoe UI Variable Text, or Segoe UI where Windows has no Variable (Windows 10).
func makeFont(dc uintptr, px int, weight uintptr) uintptr {
	for _, face := range []string{"Segoe UI Variable Text", "Segoe UI"} {
		name, _ := windows.UTF16PtrFromString(face)
		font, _, _ := pCreateFont.Call(uintptr(int32(-px)), 0, 0, 0, weight, 0, 0, 0, 1, 7, 0, quality, 0, uintptr(unsafe.Pointer(name)))
		if font == 0 {
			continue
		}
		old, _, _ := pSelectObject.Call(dc, font)
		got := make([]uint16, 64)
		n, _, _ := pGetTextFace.Call(dc, uintptr(len(got)), uintptr(unsafe.Pointer(&got[0])))
		_, _, _ = pSelectObject.Call(dc, old)
		if n > 0 && windows.UTF16ToString(got) == face {
			return font
		}
		_, _, _ = pDeleteObject.Call(font)
	}
	name, _ := windows.UTF16PtrFromString("Segoe UI")
	font, _, _ := pCreateFont.Call(uintptr(int32(-px)), 0, 0, 0, weight, 0, 0, 0, 1, 7, 0, quality, 0, uintptr(unsafe.Pointer(name)))
	return font
}

// fullScreenInFront reports whether the window in front covers the taskbar's screen AND sits
// above the taskbar (so a revealed auto-hidden taskbar over fullscreen RDP/browser still shows
// the strip immediately).
func fullScreenInFront(taskbar uintptr) bool {
	fg, _, _ := pGetForegroundWindow.Call()
	if fg == 0 || fg == taskbar {
		return false
	}
	if slices.Contains([]string{"Progman", "WorkerW", "Shell_TrayWnd", "AgentBellTray", "AgentBellStrip"}, className(fg)) {
		return false
	}
	monitor, _, _ := pMonitorFromWindow.Call(taskbar, monitorNearest)
	mi := monitorInfo{}
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	if r, _, _ := pGetMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return false
	}
	w := windowBox(fg)
	m := mi.RcMonitor.box()
	if w.L > m.L || w.T > m.T || w.R < m.R || w.B < m.B {
		return false
	}
	return windowAbove(fg, taskbar)
}

// taskbarAutoHidden reports whether Windows taskbar auto-hide is enabled.
func taskbarAutoHidden() bool {
	if pSHAppBarMessage.Find() != nil {
		return false
	}
	abd := appBarData{CbSize: uint32(unsafe.Sizeof(appBarData{}))}
	state, _, _ := pSHAppBarMessage.Call(abmGetState, uintptr(unsafe.Pointer(&abd)))
	return state&absAutoHide != 0
}

// windowAbove reports whether target sits in front of ref in the Z-order.
func windowAbove(target, ref uintptr) bool {
	if target == 0 || ref == 0 || target == ref {
		return false
	}
	for w, _, _ := pGetWindow.Call(target, gwHwndNext); w != 0; w, _, _ = pGetWindow.Call(w, gwHwndNext) {
		if w == ref {
			return true
		}
	}
	return false
}

func className(hwnd uintptr) string {
	buf := make([]uint16, 64)
	n, _, _ := pGetClassName.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n])
}

func findWindow(class string) uintptr {
	name, _ := windows.UTF16PtrFromString(class)
	h, _, _ := pFindWindow.Call(uintptr(unsafe.Pointer(name)), 0)
	return h
}

func findChild(parent uintptr, class string) uintptr {
	if parent == 0 {
		return 0
	}
	name, _ := windows.UTF16PtrFromString(class)
	h, _, _ := pFindWindowEx.Call(parent, 0, uintptr(unsafe.Pointer(name)), 0)
	return h
}

func windowBox(hwnd uintptr) box {
	var r rectW
	if hwnd == 0 {
		return box{}
	}
	if ok, _, _ := pGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return box{}
	}
	return r.box()
}

func monitorBox(hwnd uintptr) box {
	monitor, _, _ := pMonitorFromWindow.Call(hwnd, monitorNearest)
	if monitor == 0 {
		return box{}
	}
	mi := monitorInfo{}
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	if r, _, _ := pGetMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&mi))); r == 0 {
		return box{}
	}
	return mi.RcMonitor.box()
}

func isWindowVisible(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	r, _, _ := pIsWindowVisible.Call(hwnd)
	return r != 0
}

// iidIAccessible is {618736e0-3c3d-11cf-810c-00aa00389b71}.
var iidIAccessible = windows.GUID{
	Data1: 0x618736e0,
	Data2: 0x3c3d,
	Data3: 0x11cf,
	Data4: [8]byte{0x81, 0x0c, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71},
}

const (
	objIDClient = 0xFFFFFFFC // OBJID_CLIENT
	vtI4        = 3          // VT_I4
)

type variantI4 struct {
	vt         uint16
	r1, r2, r3 uint16
	val        int64
	pad        int64
}

type accObject struct{ vtbl *[23]uintptr }

//go:uintptrescapes
func (o *accObject) call(slot int, args ...uintptr) int32 {
	r, _, _ := syscall.SyscallN(o.vtbl[slot], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return int32(r)
}

// rightmostTaskButton asks MSTaskListWClass via MSAA for the right edge of its rightmost visible
// task button. ok is false if MSAA is unavailable or returns no visible button rects.
func rightmostTaskButton(hwnd uintptr) (right int, ok bool) {
	if hwnd == 0 || pAccessibleObjectFromWindow.Find() != nil {
		return 0, false
	}
	// Explorer's taskbar MSAA proxy returns childCount=0 unless COM is initialized on this thread.
	if pCoInitializeEx.Find() == nil {
		if hr, _, _ := pCoInitializeEx.Call(0, 2); hr == 0 || hr == 1 { // COINIT_APARTMENTTHREADED (S_OK / S_FALSE)
			defer func() { _, _, _ = pCoUninitialize.Call() }()
		}
	}
	var acc *accObject
	hr, _, _ := pAccessibleObjectFromWindow.Call(hwnd, objIDClient, uintptr(unsafe.Pointer(&iidIAccessible)), uintptr(unsafe.Pointer(&acc)))
	if hr != 0 || acc == nil {
		return 0, false
	}
	defer acc.call(2) // IUnknown::Release

	var count int32
	if acc.call(8, uintptr(unsafe.Pointer(&count))) != 0 || count <= 0 { // get_accChildCount
		return 0, false
	}
	var maxR int
	var found bool
	for i := int32(1); i <= count; i++ {
		var l, t, w, h int32
		v := variantI4{vt: vtI4, val: int64(i)}
		hr := acc.call(22, // accLocation
			uintptr(unsafe.Pointer(&l)), uintptr(unsafe.Pointer(&t)),
			uintptr(unsafe.Pointer(&w)), uintptr(unsafe.Pointer(&h)),
			uintptr(unsafe.Pointer(&v)))
		if hr == 0 && w > 0 && h > 0 {
			if r := int(l + w); !found || r > maxR {
				maxR, found = r, true
			}
		}
	}
	return maxR, found
}

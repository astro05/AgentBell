// SPDX-License-Identifier: MIT

package host

import (
	"image"
	"slices"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The taskbar strip (SPEC-Tray-001 D16): a layered window owned by the taskbar, so it stays just
// above it, placed left of the notification area and kept there by a 1-second timer.

var (
	pFindWindow          = user32.NewProc("FindWindowW")
	pFindWindowEx        = user32.NewProc("FindWindowExW")
	pGetWindowRect       = user32.NewProc("GetWindowRect")
	pGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	pMonitorFromWindow   = user32.NewProc("MonitorFromWindow")
	pGetMonitorInfo      = user32.NewProc("GetMonitorInfoW")
	pGetDpiForWindow     = user32.NewProc("GetDpiForWindow")
	pShowWindow          = user32.NewProc("ShowWindow")
	pSetTimer            = user32.NewProc("SetTimer")
	pUpdateLayeredWindow = user32.NewProc("UpdateLayeredWindow")
	pTrackMouseEvent     = user32.NewProc("TrackMouseEvent")
	pGetDC               = user32.NewProc("GetDC")
	pReleaseDC           = user32.NewProc("ReleaseDC")
	pGetClassName        = user32.NewProc("GetClassNameW")
	pCreateCompatibleDC  = gdi32.NewProc("CreateCompatibleDC")
	pDeleteDC            = gdi32.NewProc("DeleteDC")
	pSelectObject        = gdi32.NewProc("SelectObject")
	pCreateFont          = gdi32.NewProc("CreateFontW")
	pGetTextExtent       = gdi32.NewProc("GetTextExtentPoint32W")
	pGetTextFace         = gdi32.NewProc("GetTextFaceW")
	pSetTextColor        = gdi32.NewProc("SetTextColor")
	pSetBkMode           = gdi32.NewProc("SetBkMode")
	pTextOut             = gdi32.NewProc("TextOutW")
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
	fwSemibold      = 600
	fwNormal        = 400
	quality         = 4 // ANTIALIASED_QUALITY: grey edges, which make an alpha mask
)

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
	counts  []Count
	hover   bool
	visible bool
	drawn   string // what is drawn, to skip a redraw that changes nothing
	img     *image.NRGBA
}

// stripClass is registered once.
var stripClass *uint16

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
	_, _, _ = pSetTimer.Call(hwnd, stripTimer, 1000, 0)
}

func (s *strip) destroy() {
	if s.hwnd != 0 {
		_, _, _ = pDestroyWindow.Call(uintptr(s.hwnd))
	}
	s.hwnd, s.owner, s.visible = 0, 0, false
}

// update places and draws the strip where the taskbar is now, or hides it (D16): no taskbar,
// a taskbar that isn't horizontal, no room, a full-screen window in front, or no counts.
func (s *strip) update() {
	if s.hwnd == 0 {
		return
	}
	taskbar := findWindow("Shell_TrayWnd")
	if taskbar == 0 || taskbar != s.owner || len(s.counts) == 0 || fullScreenInFront(taskbar) {
		s.hide()
		return
	}
	tb := windowBox(taskbar)
	notify := windowBox(findChild(taskbar, "TrayNotifyWnd"))
	tasks := windowBox(findChild(findChild(findChild(taskbar, "ReBarWindow32"), "MSTaskSwWClass"), "MSTaskListWClass"))
	scale := 1.0
	if pGetDpiForWindow.Find() == nil {
		if dpi, _, _ := pGetDpiForWindow.Call(taskbar); dpi > 0 {
			scale = float64(dpi) / 96
		}
	}
	look := stripLook{counts: s.counts, scale: scale, light: lightTaskbar(), hover: s.hover, label: true}
	margin := int(4 * scale)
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
	layered(s.hwnd, img, x, y)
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
	b := []byte{byte(l.scale * 32), boolByte(l.light), boolByte(l.hover), boolByte(l.label)}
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

// layered shows img as the window's pixels at (x, y): premultiplied BGRA, blended by alpha.
func layered(hwnd windows.HWND, img *image.NRGBA, x, y int) {
	w, hgt := img.Bounds().Dx(), img.Bounds().Dy()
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
	pos := point{int32(x), int32(y)}
	size := sizeW{int32(w), int32(hgt)}
	src := point{}
	blend := blendFunction{Alpha: 255, Format: acSrcAlpha}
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

// fullScreenInFront reports whether the window in front covers the taskbar's screen: a video
// or a game, which the strip mustn't sit on.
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
	return w.L <= m.L && w.T <= m.T && w.R >= m.R && w.B >= m.B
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

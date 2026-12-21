// SPDX-License-Identifier: MIT

package host

import (
	"image"
	"image/color"
	"math"
	"slices"

	"github.com/astro05/AgentBell/internal/tray/icon"
)

// Count is one number of the taskbar strip (SPEC-Tray-001 D16): how many Sessions are in State
// (running, waiting, done).
type Count struct {
	State string
	N     int
}

// stripLabel is the word in front of the counts.
const stripLabel = "Agents"

// box is a rectangle on the screen, in pixels: left, top, right, bottom.
type box struct{ L, T, R, B int }

func (b box) w() int { return b.R - b.L }
func (b box) h() int { return b.B - b.T }

// placeStrip is where a strip w × h goes on the taskbar (D16): its right edge margin left of the
// notification area, centred on the taskbar's height. ok is false where it can't go: a taskbar
// that isn't horizontal, no notification area, or not enough room left of it (the app buttons,
// tasks, reach into it). obstacles are the taskbar's buttons that are no windows (Windows 11's
// app buttons and its Widgets button): the strip goes in the room nearest the notification area
// that holds it with margin on both sides and none of them.
func placeStrip(taskbar, notify, tasks box, obstacles []box, w, h, margin int) (x, y int, ok bool) {
	if taskbar.w() <= taskbar.h() || notify.w() <= 0 || h > taskbar.h() {
		return 0, 0, false
	}
	left := taskbar.L
	if tasks.w() > 0 {
		left = tasks.R
	}
	right, ok := freeRight(left, notify.L, obstacles, w+2*margin)
	if !ok {
		return 0, 0, false
	}
	return right - margin - w, taskbar.T + (taskbar.h()-h)/2, true
}

// freeRight is the right end of the stretch nearest to right, between left and right, that is at
// least need wide and that no obstacle reaches into; ok is false when there is none.
func freeRight(left, right int, obstacles []box, need int) (end int, ok bool) {
	byRight := slices.Clone(obstacles)
	slices.SortFunc(byRight, func(a, b box) int { return b.R - a.R })
	for _, o := range byRight {
		if o.w() <= 0 || o.L >= right {
			continue
		}
		if right-max(o.R, left) >= need {
			return right, true
		}
		right = o.L
	}
	return right, right-left >= need
}

// textMask is a line of text as coverage (0 nothing .. 255 full), px pixels high, bold or not,
// as the OS draws it: the strip's words and numbers.
type textMask func(s string, px int, bold bool) *image.Alpha

// stripLook is what the strip shows.
type stripLook struct {
	counts       []Count
	scale        float64 // the screen's scale: 1 at 96 dpi
	maxH         int     // vertical room on the taskbar in pixels; 0 means uncapped
	light, hover bool    // a light taskbar; the pointer is over the strip
	label        bool    // the word "Agents" in front
}

// The strip's measures at scale 1, in pixels (D16).
const (
	stripH      = 32 // the strip, and its hover background
	minStripH   = 16 // smallest height kept legible on ultra-compact taskbars
	tileH       = 20 // a count's tile
	tileRadius  = 4
	tileGap     = 4
	tilePad     = 5 // left and right of a number wider than the tile is high
	labelGap    = 8 // between the word and the first tile
	stripPad    = 6 // inside the hover background, left and right
	stripRadius = 4
	textPx      = 12 // the word and the numbers
)

// effectiveScale shrinks the strip proportionally when its natural height for scale exceeds maxH,
// so compact taskbars (such as Windows 10's 30 px small taskbar) show it without clipping.
func effectiveScale(scale float64, maxH int) float64 {
	if maxH <= 0 || int(math.Round(stripH*scale)) <= maxH {
		return scale
	}
	return float64(maxH) / stripH
}

// stripVisibleOnMonitor reports whether enough of a horizontal taskbar is on its monitor to show
// the strip (an auto-hidden taskbar slides almost completely off-screen).
func stripVisibleOnMonitor(taskbar, monitor box) bool {
	if taskbar.w() <= taskbar.h() {
		return false
	}
	if monitor.w() <= 0 || monitor.h() <= 0 {
		return true
	}
	visTop := max(taskbar.T, monitor.T)
	visBot := min(taskbar.B, monitor.B)
	minVis := max(4, min(8, taskbar.h()/4))
	return visBot-visTop >= minVis
}

// clipStrip cuts the strip at x, y, w × h to the taskbar's monitor, so it never shows on a
// neighbouring screen while Windows 10's taskbar slides in or out: r is the part that shows,
// srcY the first row of the strip's image in it; ok is false when none of it does.
func clipStrip(x, y, w, h int, monitor box) (r box, srcY int, ok bool) {
	r = box{x, y, x + w, y + h}
	if monitor.w() > 0 && monitor.h() > 0 {
		if r.T < monitor.T {
			srcY, r.T = monitor.T-r.T, monitor.T
		}
		r.B = min(r.B, monitor.B)
	}
	return r, srcY, r.h() > 0
}

// The WinEvent the strip follows the taskbar by: EVENT_OBJECT_LOCATIONCHANGE of the window itself
// (OBJID_WINDOW, CHILDID_SELF).
const (
	evLocChange = 0x800B
	objIDWindow = 0
	childIDSelf = 0
)

// taskbarMoved reports whether a WinEvent's arguments say a window itself moved or was resized.
// event is a DWORD and idObject, idChild are LONGs: in a 64-bit callback only their low 32 bits
// are set, the rest of each register is whatever was there before, so only those bits are read.
func taskbarMoved(event, idObject, idChild uintptr) bool {
	return uint32(event) == evLocChange && int32(idObject) == objIDWindow && int32(idChild) == childIDSelf
}

// avoidRightWidget shifts the notification area's left edge left past an adjacent taskbar widget
// (such as Windows 10's DynamicContent2) when that widget is visible immediately beside it.
func avoidRightWidget(notify, widget box) box {
	if notify.w() <= 0 || widget.w() <= 0 {
		return notify
	}
	if widget.L < notify.L && widget.R >= notify.L-2 {
		notify.L = widget.L
	}
	return notify
}

// The strip's colours: its text like the taskbar's, the hover background a shade of it.
var (
	textOnDark  = color.NRGBA{0xFF, 0xFF, 0xFF, 0xFF}
	textOnLight = color.NRGBA{0x1F, 0x1F, 0x1F, 0xFF}
)

// drawStrip draws the strip (D16): the word, then a rounded tile per count in its state's
// colour with the number in it, white (dark on amber), a tile at 0 faded; with the hover
// background when the pointer is over it. Every pixel has some alpha, so a click anywhere on the
// strip reaches it.
func drawStrip(l stripLook, text textMask) *image.NRGBA {
	eff := effectiveScale(l.scale, l.maxH)
	px := func(v float64) int { return int(math.Round(v * eff)) }
	h := max(1, px(stripH))
	th := max(1, min(h-2, px(tileH)))
	pad := max(1, px(stripPad))
	fontPx := max(1, px(textPx))
	fg := textOnDark
	if l.light {
		fg = textOnLight
	}

	type part struct {
		mask *image.Alpha
		w    int
		c    Count
	}
	var word *image.Alpha
	x := pad
	if l.label {
		word = text(stripLabel, fontPx, false)
		x += word.Bounds().Dx() + px(labelGap)
	}
	parts := make([]part, 0, len(l.counts))
	for _, c := range l.counts {
		m := text(number(c.N), fontPx, true)
		w := max(th, m.Bounds().Dx()+2*px(tilePad))
		parts = append(parts, part{m, w, c})
	}
	width := x
	for i, p := range parts {
		if i > 0 {
			width += px(tileGap)
		}
		width += p.w
	}
	width += pad

	img := image.NewNRGBA(image.Rect(0, 0, width, h))
	bg := color.NRGBA{0, 0, 0, 1} // all but invisible: the strip takes clicks where nothing is drawn
	if l.hover {
		bg = color.NRGBA{0xFF, 0xFF, 0xFF, 0x18}
		if l.light {
			bg = color.NRGBA{0, 0, 0, 0x10}
		}
	}
	fillRound(img, image.Rect(0, 0, width, h), float64(px(stripRadius)), bg)
	if word != nil {
		putMask(img, word, pad, (h-word.Bounds().Dy())/2, fg)
	}
	ty := (h - th) / 2
	for i, p := range parts {
		if i > 0 {
			x += px(tileGap)
		}
		tile := icon.Colour(p.c.State)
		ink := color.NRGBA{0xFF, 0xFF, 0xFF, 0xFF}
		if p.c.State == "waiting" {
			ink = textOnLight
		}
		if p.c.N <= 0 {
			tile.A, ink.A = 0x59, 0x99
		}
		fillRound(img, image.Rect(x, ty, x+p.w, ty+th), float64(px(tileRadius)), tile)
		putMask(img, p.mask, x+(p.w-p.mask.Bounds().Dx())/2, ty+(th-p.mask.Bounds().Dy())/2, ink)
		x += p.w
	}
	return img
}

// number is a count as the strip writes it: at most 99.
func number(n int) string {
	n = min(max(n, 0), 99)
	if n > 9 {
		return string(rune('0'+n/10)) + string(rune('0'+n%10))
	}
	return string(rune('0' + n))
}

// fillRound paints r with corners of radius rad in c over img, its edges smoothed.
func fillRound(img *image.NRGBA, r image.Rectangle, rad float64, c color.NRGBA) {
	const n = 4 // samples a side
	r = r.Intersect(img.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			hits := 0
			for sy := range n {
				for sx := range n {
					fx := float64(x) + (float64(sx)+0.5)/n
					fy := float64(y) + (float64(sy)+0.5)/n
					cx := math.Max(float64(r.Min.X)+rad, math.Min(float64(r.Max.X)-rad, fx))
					cy := math.Max(float64(r.Min.Y)+rad, math.Min(float64(r.Max.Y)-rad, fy))
					if math.Hypot(fx-cx, fy-cy) <= rad {
						hits++
					}
				}
			}
			if hits > 0 {
				blend(img, x, y, c, float64(hits)/n/n)
			}
		}
	}
}

// putMask paints c through mask, its top left at (x, y), over img.
func putMask(img *image.NRGBA, mask *image.Alpha, x, y int, c color.NRGBA) {
	b := mask.Bounds()
	for my := b.Min.Y; my < b.Max.Y; my++ {
		for mx := b.Min.X; mx < b.Max.X; mx++ {
			if a := mask.AlphaAt(mx, my).A; a > 0 {
				px, py := x+mx-b.Min.X, y+my-b.Min.Y
				if image.Pt(px, py).In(img.Bounds()) {
					blend(img, px, py, c, float64(a)/255)
				}
			}
		}
	}
}

// blend puts c, at coverage k, over the pixel (x, y).
func blend(img *image.NRGBA, x, y int, c color.NRGBA, k float64) {
	sa := float64(c.A) / 255 * k
	d := img.NRGBAAt(x, y)
	da := float64(d.A) / 255
	oa := sa + da*(1-sa)
	if oa == 0 {
		return
	}
	mix := func(s, d uint8) uint8 {
		return uint8(math.Round((float64(s)*sa + float64(d)*da*(1-sa)) / oa))
	}
	img.SetNRGBA(x, y, color.NRGBA{mix(c.R, d.R), mix(c.G, d.G), mix(c.B, d.B), uint8(math.Round(oa * 255))})
}

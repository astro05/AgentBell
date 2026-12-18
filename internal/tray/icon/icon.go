// SPDX-License-Identifier: MIT

// Package icon draws the Tray icon (SPEC-Tray-001 D12): a bell in grey (idle), blue (running) or
// amber (waiting), with a slash when muted, and the badge on Windows and Linux. The bell is drawn
// from its shape at run time, in any size the OS asks for; tools/genicons writes it as PNG files
// (testdata/) so a change to the drawing shows in review.
package icon

import (
	"image"
	"image/color"
	"math"
)

//go:generate go run ../../../tools/genicons -o testdata

// States are the icon's states, in the order of D12.
var States = []string{"idle", "running", "waiting"}

// Sizes are the sizes the reference images are written in, in pixels.
var Sizes = []int{16, 20, 24, 32}

// palette is the colour of each state (D12, D14): grey idle and done, green running, amber
// waiting, red error.
var palette = map[string]color.NRGBA{
	"idle":    {0x8A, 0x8A, 0x8A, 0xFF},
	"running": {0x2D, 0xA4, 0x4E, 0xFF},
	"waiting": {0xF5, 0xA6, 0x23, 0xFF},
	"done":    {0x8A, 0x8A, 0x8A, 0xFF},
	"error":   {0xD9, 0x30, 0x25, 0xFF},
}

// colour is state's colour; grey for a state it doesn't know.
func colour(state string) color.NRGBA {
	if c, ok := palette[state]; ok {
		return c
	}
	return palette["idle"]
}

// samples is how many samples a pixel's side gets: the edges are smoothed.
const samples = 8

// Draw is the bell of state ("idle", "running", "waiting"; anything else is idle) in that
// state's colour, muted or not, size pixels square: the icon on Linux and macOS.
func Draw(state string, muted bool, size int) *image.NRGBA {
	if state != "running" && state != "waiting" {
		state = "idle"
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	b := bell(muted)
	paint(img, func(x, y float64) bool { return b(x, y) || muted && slash(x, y) }, colour(state))
	return img
}

// The colours of the Windows glyph (D16): white on a dark taskbar, near black on a light one.
var (
	onDark  = color.NRGBA{0xFF, 0xFF, 0xFF, 0xFF}
	onLight = color.NRGBA{0x1F, 0x1F, 0x1F, 0xFF}
)

// Glyph is the bell as the Windows taskbar shows it (D16): one colour that suits the taskbar
// (light: a light taskbar), with a dot of the state's colour at the bottom right while an
// Agent runs or waits, cut into the bell, and the slash when muted.
func Glyph(state string, muted, light bool, size int) *image.NRGBA {
	fg := onDark
	if light {
		fg = onLight
	}
	dot := state == "running" || state == "waiting"
	b := bell(muted)
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	paint(img, func(x, y float64) bool {
		if dot && math.Hypot(x-0.77, y-0.77) < 0.30 {
			return false
		}
		return b(x, y) || muted && slash(x, y)
	}, fg)
	if dot {
		paint(img, func(x, y float64) bool { return math.Hypot(x-0.77, y-0.77) < 0.22 }, colour(state))
	}
	return img
}

// Count is a count icon of the Windows taskbar (D16): n, at most 99, in a rounded square of
// state's colour, size pixels square; faded when n is 0.
func Count(state string, n, size int) *image.NRGBA {
	bg := colour(state)
	fg := onDark
	if state == "waiting" {
		fg = onLight // dark digits on amber read better than white
	}
	if n <= 0 {
		bg.A = 0x5C
		n = 0
	}
	n = min(n, 99)
	label := string(rune('0' + n%10))
	h := 0.58
	if n > 9 {
		label = string(rune('0'+n/10)) + label
		h = 0.48
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	paint(img, roundedSquare(0.04, 0.96, 0.26), bg)
	// The strokes get thicker as the icon gets smaller, so a 16-pixel count stays readable.
	w := 0.15 + 0.06*math.Max(0, (24-float64(size))/8)
	paint(img, text(label, 0.5, 0.5, h, w), fg)
	return img
}

// Image is Draw with the badge drawn on it when badge isn't "" (D12: Windows and Linux).
func Image(state string, muted bool, size int, badge string) *image.NRGBA {
	img := Draw(state, muted, size)
	if badge != "" {
		drawBadge(img, badge)
	}
	return img
}

// Dot is a Card row's state dot (D14): a smoothed disc in the colour of state ("running",
// "waiting", "done", "error"; anything else is grey), its diameter 5/8 of size, centred in a
// clear square size pixels wide.
func Dot(state string, size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	paint(img, func(x, y float64) bool { return math.Hypot(x-0.5, y-0.5) < 0.3125 }, colour(state))
	return img
}

// The badge's colours: white digits on red.
var (
	badgeFill = color.NRGBA{0xD9, 0x30, 0x25, 0xFF}
	badgeText = color.NRGBA{0xFF, 0xFF, 0xFF, 0xFF}
)

// glyphs are the badge's digits and "+", 3 by 5 pixels, a row a string.
var glyphs = map[rune][5]string{
	'0': {"###", "#.#", "#.#", "#.#", "###"},
	'1': {".#.", "##.", ".#.", ".#.", "###"},
	'2': {"###", "..#", "###", "#..", "###"},
	'3': {"###", "..#", "###", "..#", "###"},
	'4': {"#.#", "#.#", "###", "..#", "..#"},
	'5': {"###", "#..", "###", "..#", "###"},
	'6': {"###", "#..", "###", "#.#", "###"},
	'7': {"###", "..#", "..#", ".#.", ".#."},
	'8': {"###", "#.#", "###", "#.#", "###"},
	'9': {"###", "#.#", "###", "..#", "###"},
	'+': {"...", ".#.", "###", ".#.", "..."},
}

// drawBadge draws badge in a red box at the bottom right, its digits scaled to the icon.
func drawBadge(img *image.NRGBA, badge string) {
	size := img.Bounds().Dx()
	scale := max(1, size/16)
	textW := (len(badge)*4 - 1) * scale
	textH := 5 * scale
	pad := scale
	w, h := textW+2*pad, textH+2*pad
	x0, y0 := size-w, size-h
	fill(img, image.Rect(x0, y0, size, size), badgeFill)
	x := x0 + pad
	for _, r := range badge {
		g, ok := glyphs[r]
		if !ok {
			continue
		}
		for gy, row := range g {
			for gx, c := range row {
				if c == '#' {
					fill(img, image.Rect(x+gx*scale, y0+pad+gy*scale, x+(gx+1)*scale, y0+pad+(gy+1)*scale), badgeText)
				}
			}
		}
		x += 4 * scale
	}
}

// fill paints r, within img, in c.
func fill(img *image.NRGBA, r image.Rectangle, c color.NRGBA) {
	r = r.Intersect(img.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
}

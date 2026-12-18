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

// The colours of D12.
var colours = map[string]color.NRGBA{
	"idle":    {0x8A, 0x8A, 0x8A, 0xFF},
	"running": {0x2F, 0x7B, 0xEA, 0xFF},
	"waiting": {0xF5, 0xA6, 0x23, 0xFF},
}

// samples is how many samples a pixel's side gets: the edges are smoothed.
const samples = 8

// Draw is the bell of state ("idle", "running", "waiting"; anything else is idle), muted or not,
// size pixels square.
func Draw(state string, muted bool, size int) *image.NRGBA {
	c, ok := colours[state]
	if !ok {
		c = colours["idle"]
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for py := range size {
		for px := range size {
			hits := 0
			for sy := range samples {
				for sx := range samples {
					x := (float64(px) + (float64(sx)+0.5)/samples) / float64(size)
					y := (float64(py) + (float64(sy)+0.5)/samples) / float64(size)
					if inside(x, y, muted) {
						hits++
					}
				}
			}
			if hits > 0 {
				a := uint8(math.Round(float64(c.A) * float64(hits) / samples / samples))
				img.SetNRGBA(px, py, color.NRGBA{c.R, c.G, c.B, a})
			}
		}
	}
	return img
}

// inside reports whether the point (x, y), both 0..1 from the top left, is part of the bell.
func inside(x, y float64, muted bool) bool {
	if muted {
		// The slash, from top left to bottom right, with a clear gap on each side.
		d := (x - y) / math.Sqrt2
		if math.Abs(d) < 0.06 && x > 0.08 && x < 0.92 {
			return true
		}
		if math.Abs(d) < 0.12 {
			return false
		}
	}
	dx := x - 0.5
	switch {
	case math.Hypot(dx, y-0.12) < 0.07: // the knob on top
		return true
	case math.Hypot(dx, y-0.86) < 0.09 && y > 0.78: // the clapper
		return true
	case y >= 0.70 && y <= 0.79: // the rim
		return math.Abs(dx) < 0.44
	case y >= 0.16 && y < 0.70: // the body: narrow at the top, flaring towards the rim
		t := (y - 0.16) / 0.54
		half := 0.17 + 0.19*math.Pow(t, 1.6)
		return math.Abs(dx) < half
	}
	return false
}

// Image is Draw with the badge drawn on it when badge isn't "" (D12: Windows and Linux).
func Image(state string, muted bool, size int, badge string) *image.NRGBA {
	img := Draw(state, muted, size)
	if badge != "" {
		drawBadge(img, badge)
	}
	return img
}

// dotColours are the colours of a Card row's state dot (D14): the icon's blue and amber, green
// for done, the badge's red for error.
var dotColours = map[string]color.NRGBA{
	"running": {0x2F, 0x7B, 0xEA, 0xFF},
	"waiting": {0xF5, 0xA6, 0x23, 0xFF},
	"done":    {0x2D, 0xA4, 0x4E, 0xFF},
	"error":   {0xD9, 0x30, 0x25, 0xFF},
}

// Dot is a Card row's state dot (D14): a smoothed disc in the colour of state ("running",
// "waiting", "done", "error"; anything else is grey), its diameter 5/8 of size, centred in a
// clear square size pixels wide.
func Dot(state string, size int) *image.NRGBA {
	c, ok := dotColours[state]
	if !ok {
		c = colours["idle"]
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const r = 0.3125 // 5/16: a diameter of 5/8
	for py := range size {
		for px := range size {
			hits := 0
			for sy := range samples {
				for sx := range samples {
					x := (float64(px) + (float64(sx)+0.5)/samples) / float64(size)
					y := (float64(py) + (float64(sy)+0.5)/samples) / float64(size)
					if math.Hypot(x-0.5, y-0.5) < r {
						hits++
					}
				}
			}
			if hits > 0 {
				img.SetNRGBA(px, py, color.NRGBA{c.R, c.G, c.B, uint8(math.Round(float64(c.A) * float64(hits) / samples / samples))})
			}
		}
	}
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

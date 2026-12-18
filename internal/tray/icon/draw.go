// SPDX-License-Identifier: MIT

package icon

import (
	"image"
	"image/color"
	"math"
)

// shape reports whether the point (x, y), both 0..1 from the top left, is inside a figure.
type shape func(x, y float64) bool

// paint draws in, smoothed by samples×samples samples a pixel, in c onto img (over what is
// there).
func paint(img *image.NRGBA, in shape, c color.NRGBA) {
	size := img.Bounds().Dx()
	for py := range size {
		for px := range size {
			hits := 0
			for sy := range samples {
				for sx := range samples {
					x := (float64(px) + (float64(sx)+0.5)/samples) / float64(size)
					y := (float64(py) + (float64(sy)+0.5)/samples) / float64(size)
					if in(x, y) {
						hits++
					}
				}
			}
			if hits > 0 {
				over(img, px, py, c, float64(hits)/samples/samples)
			}
		}
	}
}

// over blends c, at coverage k (0..1), over the pixel (x, y) of img.
func over(img *image.NRGBA, x, y int, c color.NRGBA, k float64) {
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

// bell is the bell of D12: a round dome, sides flaring to a rim with round ends, the clapper
// below and a knob on top. muted cuts a gap for the slash, which slash draws.
func bell(muted bool) shape {
	return func(x, y float64) bool {
		if muted && math.Abs((x-y)/math.Sqrt2) < 0.11 {
			return false
		}
		dx := x - 0.5
		switch {
		case math.Hypot(dx, y-0.11) < 0.055: // the knob
			return true
		case segment(x, y, 0.17, 0.745, 0.83, 0.745) < 0.05: // the rim
			return true
		case y > 0.80 && math.Hypot(dx, y-0.80) < 0.105: // the clapper
			return true
		case y >= 0.16 && y < 0.38: // the dome
			return math.Hypot(dx, y-0.38) < 0.22
		case y >= 0.38 && y < 0.75: // the sides
			t := (y - 0.38) / 0.37
			return math.Abs(dx) < 0.22+0.10*t*t
		}
		return false
	}
}

// slash is the muted variant's stroke, top left to bottom right.
func slash(x, y float64) bool {
	return segment(x, y, 0.1, 0.1, 0.9, 0.9) < 0.045
}

// segment is the distance from (x, y) to the segment (ax, ay)–(bx, by).
func segment(x, y, ax, ay, bx, by float64) float64 {
	vx, vy := bx-ax, by-ay
	t := ((x-ax)*vx + (y-ay)*vy) / (vx*vx + vy*vy)
	t = math.Max(0, math.Min(1, t))
	return math.Hypot(x-(ax+t*vx), y-(ay+t*vy))
}

// roundedSquare is a square from lo to hi on both axes with corners of radius r.
func roundedSquare(lo, hi, r float64) shape {
	return func(x, y float64) bool {
		cx := math.Max(lo+r, math.Min(hi-r, x))
		cy := math.Max(lo+r, math.Min(hi-r, y))
		return math.Hypot(x-cx, y-cy) <= r
	}
}

// pt is a point of a digit, in a box 0.62 wide and 1 high.
type pt struct{ x, y float64 }

// arc is the points of an ellipse from a0 to a1 degrees (0 right, 90 down), every 10°.
func arc(cx, cy, rx, ry, a0, a1 float64) []pt {
	var out []pt
	for a := a0; ; a += 10 {
		a = math.Min(a, a1)
		r := a * math.Pi / 180
		out = append(out, pt{cx + rx*math.Cos(r), cy + ry*math.Sin(r)})
		if a >= a1 {
			return out
		}
	}
}

func join(parts ...[]pt) []pt {
	var out []pt
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// digitW is a digit's width, for a height of 1.
const digitW = 0.62

// digits are the strokes of each character the counts use: polylines in a box digitW wide
// and 1 high.
var digits = map[rune][][]pt{
	'0': {arc(0.31, 0.5, 0.26, 0.45, 0, 360)},
	'1': {{{0.10, 0.22}, {0.36, 0.04}, {0.36, 0.96}}},
	'2': {join(arc(0.31, 0.29, 0.25, 0.25, 195, 400), []pt{{0.05, 0.96}, {0.59, 0.96}})},
	'3': {arc(0.31, 0.27, 0.24, 0.23, 200, 450), arc(0.31, 0.73, 0.27, 0.23, 270, 520)},
	'4': {{{0.46, 0.96}, {0.46, 0.04}, {0.03, 0.68}, {0.61, 0.68}}},
	'5': {join([]pt{{0.56, 0.04}, {0.12, 0.04}, {0.09, 0.50}}, arc(0.31, 0.67, 0.27, 0.29, 215, 520))},
	'6': {arc(0.31, 0.69, 0.26, 0.27, 0, 360), {{0.45, 0.04}, {0.08, 0.60}}},
	'7': {{{0.04, 0.04}, {0.58, 0.04}, {0.22, 0.96}}},
	'8': {arc(0.31, 0.27, 0.22, 0.23, 0, 360), arc(0.31, 0.73, 0.26, 0.23, 0, 360)},
	'9': {arc(0.31, 0.31, 0.26, 0.27, 0, 360), {{0.54, 0.40}, {0.17, 0.96}}},
}

// text is the shape of s, h high (0..1 of the icon), centred on (cx, cy), its strokes w wide
// (for a height of 1).
func text(s string, cx, cy, h, w float64) shape {
	const gap = 0.14
	n := float64(len([]rune(s)))
	width := (n*digitW + (n-1)*gap) * h
	x0, y0 := cx-width/2, cy-h/2
	var segs [][4]float64
	i := 0.0
	for _, r := range s {
		for _, line := range digits[r] {
			for k := 1; k < len(line); k++ {
				a, b := line[k-1], line[k]
				ox := x0 + i*(digitW+gap)*h
				segs = append(segs, [4]float64{ox + a.x*h, y0 + a.y*h, ox + b.x*h, y0 + b.y*h})
			}
		}
		i++
	}
	half := w * h / 2
	return func(x, y float64) bool {
		for _, s := range segs {
			if segment(x, y, s[0], s[1], s[2], s[3]) < half {
				return true
			}
		}
		return false
	}
}

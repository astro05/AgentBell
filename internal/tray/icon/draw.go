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

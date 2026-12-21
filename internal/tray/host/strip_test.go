// SPDX-License-Identifier: MIT

package host

import (
	"image"
	"image/color"
	"testing"
)

// fakeText is a text mask of solid blocks: 6 pixels a character wide (7 bold), px high.
func fakeText(s string, px int, bold bool) *image.Alpha {
	w := 6
	if bold {
		w = 7
	}
	m := image.NewAlpha(image.Rect(0, 0, w*len(s), px))
	for i := range m.Pix {
		m.Pix[i] = 0xFF
	}
	return m
}

func TestStrip(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-31 the strip goes left of the notification area, or nowhere", func(t *testing.T) {
		taskbar := box{0, 1040, 1920, 1080}
		notify := box{1610, 1040, 1920, 1080}
		tasks := box{620, 1040, 998, 1080}
		if x, y, ok := placeStrip(taskbar, notify, tasks, nil, 120, 32, 4); !ok || x != 1610-4-120 || y != 1044 {
			t.Errorf("placed at %d,%d %v; want 1486,1044", x, y, ok)
		}
		if _, _, ok := placeStrip(taskbar, notify, box{620, 1040, 1500, 1080}, nil, 120, 32, 4); ok {
			t.Error("placed over the app buttons")
		}
		if x, _, ok := placeStrip(taskbar, notify, box{}, nil, 120, 32, 4); !ok || x != 1486 {
			t.Errorf("with no task list found: %d %v; want 1486 true", x, ok)
		}
		for name, c := range map[string][2]box{
			"vertical taskbar":     {{0, 0, 48, 1080}, {0, 900, 48, 1080}},
			"no notification area": {taskbar, {}},
			"taskbar too low":      {{0, 1060, 1920, 1080}, {1610, 1060, 1920, 1080}},
		} {
			if _, _, ok := placeStrip(c[0], c[1], box{}, nil, 120, 32, 4); ok {
				t.Errorf("%s: placed", name)
			}
		}
	})

	t.Run("SPEC-Tray-001-AC-31 the strip draws the word, then a tile per count in its colour", func(t *testing.T) {
		counts := []Count{{"running", 2}, {"waiting", 0}, {"done", 12}}
		for _, light := range []bool{false, true} {
			img := drawStrip(stripLook{counts: counts, scale: 1, light: light, label: true}, fakeText)
			// pad 6, word 36, gap 8, tiles 20, 20 and 14+10=24 with gaps of 4, pad 6
			if w, h := img.Bounds().Dx(), img.Bounds().Dy(); w != 6+36+8+20+4+20+4+24+6 || h != 32 {
				t.Fatalf("light %v: size %dx%d", light, w, h)
			}
			word := img.NRGBAAt(6+18, 16)
			if want := (color.NRGBA{0xFF, 0xFF, 0xFF, 0xFF}); light {
				if word != (color.NRGBA{0x1F, 0x1F, 0x1F, 0xFF}) {
					t.Errorf("light: word %v", word)
				}
			} else if word != want {
				t.Errorf("dark: word %v", word)
			}
			x := 6 + 36 + 8
			if c := img.NRGBAAt(x+1, 16); c.R != 0x2D || c.G != 0xA4 || c.B != 0x4E || c.A != 0xFF {
				t.Errorf("running tile %v; want green", c)
			}
			if c := img.NRGBAAt(x+10, 16); c != (color.NRGBA{0xFF, 0xFF, 0xFF, 0xFF}) {
				t.Errorf("running number %v; want white", c)
			}
			x += 24
			if c := img.NRGBAAt(x+1, 16); c.A == 0xFF || c.A < 0x40 {
				t.Errorf("the 0 tile's alpha is %d; want faded", c.A)
			}
			x += 24
			if c := img.NRGBAAt(x+1, 16); c.R != 0x8A || c.A != 0xFF {
				t.Errorf("done tile %v; want grey", c)
			}
			for _, p := range []image.Point{{0, 0}, {2, 16}, {img.Bounds().Dx() - 1, 16}} {
				if a := img.NRGBAAt(p.X, p.Y).A; a == 0 && p != (image.Point{0, 0}) {
					t.Errorf("pixel %v has no alpha: a click there would miss the strip", p)
				}
			}
		}
		plain := drawStrip(stripLook{counts: counts, scale: 1}, fakeText)
		hover := drawStrip(stripLook{counts: counts, scale: 1, hover: true}, fakeText)
		if plain.Bounds().Dx() != 6+20+4+20+4+24+6 {
			t.Errorf("without the word: width %d", plain.Bounds().Dx())
		}
		if a, b := plain.NRGBAAt(3, 16).A, hover.NRGBAAt(3, 16).A; b <= a {
			t.Errorf("hover alpha %d, plain %d: want a visible hover background", b, a)
		}
		if big := drawStrip(stripLook{counts: counts, scale: 1.5, label: true}, fakeText); big.Bounds().Dy() != 48 {
			t.Errorf("at 150%%: height %d; want 48", big.Bounds().Dy())
		}
		if number(250) != "99" || number(-1) != "0" || number(7) != "7" {
			t.Error("numbers aren't 0..99")
		}
	})

	t.Run("SPEC-Tray-001-AC-45 the strip adapts to compact taskbars, auto-hide and widgets", func(t *testing.T) {
		counts := []Count{{"running", 1}, {"waiting", 2}, {"done", 3}}
		for _, tc := range []struct {
			name  string
			scale float64
			maxH  int
			wantH int
		}{
			{"win10 small 100%", 1, 26, 26},
			{"win10 small 125%", 1.25, 34, 34},
			{"win10 small 150%", 1.5, 41, 41},
			{"win10 normal 100%", 1, 36, 32},
			{"win11 normal 150%", 1.5, 68, 48},
			{"unconstrained 100%", 1, 0, 32},
		} {
			img := drawStrip(stripLook{counts: counts, scale: tc.scale, maxH: tc.maxH, label: true}, fakeText)
			if got := img.Bounds().Dy(); got != tc.wantH {
				t.Errorf("%s: height %d; want %d", tc.name, got, tc.wantH)
			}
			if img.Bounds().Dx() <= 0 {
				t.Errorf("%s: empty width", tc.name)
			}
		}
		if _, _, ok := placeStrip(box{0, 1050, 1920, 1080}, box{1686, 1050, 1920, 1080}, box{108, 1050, 518, 1080}, nil, 120, 26, 4); !ok {
			t.Error("26 px strip should fit on a 30 px taskbar")
		}
		mon := box{0, 0, 1920, 1080}
		if !stripVisibleOnMonitor(box{0, 1050, 1920, 1080}, mon) {
			t.Error("visible bottom taskbar reported hidden")
		}
		if stripVisibleOnMonitor(box{0, 1078, 1920, 1108}, mon) {
			t.Error("auto-hidden bottom taskbar reported visible")
		}
		if !stripVisibleOnMonitor(box{0, 0, 1920, 30}, mon) {
			t.Error("visible top taskbar reported hidden")
		}
		if stripVisibleOnMonitor(box{0, -28, 1920, 2}, mon) {
			t.Error("auto-hidden top taskbar reported visible")
		}
		if stripVisibleOnMonitor(box{0, 0, 48, 1080}, mon) {
			t.Error("vertical taskbar reported visible")
		}
		notify := box{1686, 1050, 1920, 1080}
		widget := box{1650, 1050, 1686, 1080}
		if got := avoidRightWidget(notify, widget); got.L != 1650 {
			t.Errorf("widget right edge: got L=%d; want 1650", got.L)
		}
		if got := avoidRightWidget(notify, box{100, 1050, 200, 1080}); got.L != 1686 {
			t.Errorf("unrelated widget shifted right edge: got L=%d; want 1686", got.L)
		}
	})

	t.Run("SPEC-Tray-001-AC-47 the strip follows every move of the taskbar at once, cut to its screen", func(t *testing.T) {
		// The registers as Windows hands them over: the low 32 bits set, the rest left over
		// (seen live: idChild 0x7ff600000000 for CHILDID_SELF).
		const junk = 0x7ff6_0000_0000
		if !taskbarMoved(0x800B, 0, 0) || !taskbarMoved(junk|0x800B, junk, junk) {
			t.Error("the taskbar's own move not seen when the registers' upper halves hold leftovers")
		}
		if !taskbarMoved(0x800B, 0xFFFF_FFFF_0000_0000, 0) {
			t.Error("upper bits of idObject read")
		}
		for name, a := range map[string][3]uintptr{
			"another event":      {0x800A, 0, 0},
			"a child object":     {0x800B, 0, junk | 3},
			"the caret (-8)":     {0x800B, 0xFFFF_FFF8, 0},
			"the cursor (-9)":    {0x800B, junk | 0xFFFF_FFF7, 0},
			"event in high bits": {0x800B_0000_0000, 0, 0},
		} {
			if taskbarMoved(a[0], a[1], a[2]) {
				t.Errorf("%s taken for the taskbar's move", name)
			}
		}
		mon := box{0, 0, 1920, 1080}
		if r, src, ok := clipStrip(1600, 1048, 120, 32, mon); !ok || r != (box{1600, 1048, 1720, 1080}) || src != 0 {
			t.Errorf("shown taskbar: %v src %d %v; want in place", r, src, ok)
		}
		// Windows 10's taskbar half slid in: the strip goes with it, cut at the screen's edge.
		if r, src, ok := clipStrip(1600, 1066, 120, 32, mon); !ok || r != (box{1600, 1066, 1720, 1080}) || src != 0 {
			t.Errorf("bottom, half in: %v src %d %v; want {1600 1066 1720 1080}", r, src, ok)
		}
		if r, src, ok := clipStrip(1600, -20, 120, 32, mon); !ok || r != (box{1600, 0, 1720, 12}) || src != 20 {
			t.Errorf("top, half in: %v src %d %v; want {1600 0 1720 12} src 20", r, src, ok)
		}
		if _, _, ok := clipStrip(1600, 1090, 120, 32, mon); ok {
			t.Error("strip below the screen: shown")
		}
	})

	t.Run("SPEC-Tray-001-AC-48 the strip keeps off every button of the taskbar", func(t *testing.T) {
		// Windows 11, as measured: a 32 px taskbar whose task list window ends at x 312 while its
		// buttons, which are no windows, go on to 524; the Widgets button beside the notification area.
		taskbar := box{0, 1048, 1920, 1080}
		notify := box{1779, 1048, 1920, 1080}
		tasks := box{40, 1048, 312, 1080}
		start := box{0, 1048, 40, 1080}
		apps := box{101, 1048, 524, 1080}
		widgets := box{1615, 1048, 1767, 1080}
		clock := box{1851, 1048, 1908, 1080} // in the notification area: never in the way
		for name, c := range map[string]struct {
			buttons []box
			w       int
			x       int
			ok      bool
		}{
			"no Widgets button: beside the notification area": {[]box{start, apps, clock}, 113, 1779 - 4 - 113, true},
			"left of the Widgets button":                      {[]box{start, apps, widgets, clock}, 113, 1615 - 4 - 113, true},
			"buttons in any order":                            {[]box{widgets, clock, apps, start}, 113, 1615 - 4 - 113, true},
			"room between Widgets and the notification area":  {[]box{apps, {1400, 1048, 1552, 1080}}, 113, 1779 - 4 - 113, true},
			"app buttons past the task list window":           {[]box{{101, 1048, 1700, 1080}}, 113, 0, false},
			"no room with the word":                           {[]box{{101, 1048, 1500, 1080}, widgets}, 113, 0, false},
			"room without the word":                           {[]box{{101, 1048, 1500, 1080}, widgets}, 77, 1615 - 4 - 77, true},
			"app buttons up to the Widgets button":            {[]box{{101, 1048, 1610, 1080}, widgets}, 77, 0, false},
			"a button without a size":                         {[]box{apps, {1700, 1048, 1700, 1048}}, 113, 1779 - 4 - 113, true},
		} {
			x, y, ok := placeStrip(taskbar, notify, tasks, c.buttons, c.w, 28, 4)
			if ok != c.ok || ok && (x != c.x || y != 1050) {
				t.Errorf("%s: placed at %d,%d %v; want %d,1050 %v", name, x, y, ok, c.x, c.ok)
			}
		}
	})
}

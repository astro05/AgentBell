// SPDX-License-Identifier: MIT

package icon_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/tray/icon"
)

// name is the reference image of one icon, in testdata.
func name(state string, muted bool, size int) string {
	if muted {
		return fmt.Sprintf("%s-muted-%d.png", state, size)
	}
	return fmt.Sprintf("%s-%d.png", state, size)
}

func TestIcons(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-23 the drawn icons are the reference images, and genicons writes the same pixels", func(t *testing.T) {
		n := 0
		for _, state := range icon.States {
			for _, muted := range []bool{false, true} {
				for _, size := range icon.Sizes {
					n++
					file := filepath.Join("testdata", name(state, muted, size))
					b, err := os.ReadFile(file)
					if err != nil {
						t.Fatal(err)
					}
					ref, err := png.Decode(bytes.NewReader(b))
					if err != nil {
						t.Fatalf("%s: %v", file, err)
					}
					drawn := icon.Draw(state, muted, size)
					if !samePixels(ref, drawn) {
						t.Errorf("%s differs from the drawn icon: run go generate ./internal/tray/icon", file)
					}
				}
			}
		}

		if _, err := exec.LookPath("go"); err != nil {
			t.Skip("no Go toolchain here to run genicons")
		}
		out := t.TempDir()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if b, err := exec.CommandContext(ctx, "go", "run", "../../../tools/genicons", "-o", out).CombinedOutput(); err != nil {
			t.Fatalf("genicons: %v\n%s", err, b)
		}
		entries, _ := os.ReadDir(out)
		if len(entries) != n {
			t.Errorf("genicons wrote %d files; want %d", len(entries), n)
		}
		// Pixels, not bytes: Go's PNG encoder writes the same image to different bytes in
		// different Go releases (1.26 and 1.27 do), and CI's Go needn't be the one that wrote
		// testdata.
		for _, e := range entries {
			made, err := decode(filepath.Join(out, e.Name()))
			if err != nil {
				t.Errorf("genicons: %v", err)
				continue
			}
			ref, err := decode(filepath.Join("testdata", e.Name()))
			if err != nil {
				t.Errorf("%s has no reference image: %v", e.Name(), err)
				continue
			}
			if !samePixels(ref, made) {
				t.Errorf("%s differs from testdata: run go generate ./internal/tray/icon", e.Name())
			}
		}
	})

	t.Run("SPEC-Tray-001-AC-23 the badge is drawn on the image, in any size", func(t *testing.T) {
		plain := icon.Image("waiting", false, 32, "")
		badged := icon.Image("waiting", false, 32, "9+")
		if bytes.Equal(plain.Pix, badged.Pix) {
			t.Error("the badge 9+ changed nothing")
		}
		if c := badged.NRGBAAt(31, 31); c.R != 0xD9 || c.A != 0xFF {
			t.Errorf("the bottom right pixel is %v; want the badge's red", c)
		}
		if img := icon.Image("running", false, 22, "3"); img.Bounds().Dx() != 22 || img.NRGBAAt(11, 11).A == 0 {
			t.Error("a 22-pixel icon has no bell")
		}
	})
}

func TestDot(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-25 a row's state dot is a disc in its state's colour, in any size", func(t *testing.T) {
		for state, want := range map[string][3]uint8{
			"running": {0x2D, 0xA4, 0x4E}, "waiting": {0xF5, 0xA6, 0x23},
			"done": {0x8A, 0x8A, 0x8A}, "error": {0xD9, 0x30, 0x25}, "other": {0x8A, 0x8A, 0x8A},
		} {
			for _, size := range []int{16, 20, 24, 32} {
				img := icon.Dot(state, size)
				if img.Bounds().Dx() != size || img.Bounds().Dy() != size {
					t.Fatalf("%s %d: bounds %v", state, size, img.Bounds())
				}
				if c := img.NRGBAAt(size/2, size/2); c.R != want[0] || c.G != want[1] || c.B != want[2] || c.A != 0xFF {
					t.Errorf("%s %d: centre %v; want %v opaque", state, size, c, want)
				}
				for _, p := range [][2]int{{0, 0}, {size - 1, 0}, {0, size - 1}, {size - 1, size - 1}, {size / 2, 0}, {0, size / 2}} {
					if a := img.NRGBAAt(p[0], p[1]).A; a != 0 {
						t.Errorf("%s %d: pixel %v has alpha %d; want a clear border", state, size, p, a)
					}
				}
			}
		}
	})
}

// samePixels reports whether a and b have the same size and colours.
// decode reads the PNG file.
func decode(file string) (image.Image, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return png.Decode(bytes.NewReader(b))
}

func samePixels(a, b image.Image) bool {
	if a.Bounds() != b.Bounds() {
		return false
	}
	for y := a.Bounds().Min.Y; y < a.Bounds().Max.Y; y++ {
		for x := a.Bounds().Min.X; x < a.Bounds().Max.X; x++ {
			r1, g1, b1, a1 := a.At(x, y).RGBA()
			r2, g2, b2, a2 := b.At(x, y).RGBA()
			if r1 != r2 || g1 != g2 || b1 != b2 || a1 != a2 {
				return false
			}
		}
	}
	return true
}

func TestTaskbar(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-27 the Windows bell is one colour for the taskbar, with the state's dot", func(t *testing.T) {
		for _, light := range []bool{false, true} {
			fg := uint8(0xFF)
			if light {
				fg = 0x1F
			}
			for _, size := range []int{16, 24, 32} {
				idle := icon.Glyph("idle", false, light, size)
				for y := range size {
					for x := range size {
						if c := idle.NRGBAAt(x, y); c.A > 0 && (c.R != fg || c.G != fg || c.B != fg) {
							t.Fatalf("light %v %d: idle pixel %d,%d is %v; want only %02X", light, size, x, y, c, fg)
						}
					}
				}
				if c := idle.NRGBAAt(size/2, size/2); c.A != 0xFF {
					t.Errorf("light %v %d: no bell in the middle (%v)", light, size, c)
				}
				for state, want := range map[string][3]uint8{"running": {0x2D, 0xA4, 0x4E}, "waiting": {0xF5, 0xA6, 0x23}} {
					img := icon.Glyph(state, false, light, size)
					p := int(0.77 * float64(size))
					if c := img.NRGBAAt(p, p); c.R != want[0] || c.G != want[1] || c.B != want[2] || c.A != 0xFF {
						t.Errorf("light %v %d %s: dot %v; want %v", light, size, state, c, want)
					}
				}
				if bytes.Equal(icon.Glyph("idle", true, light, size).Pix, idle.Pix) {
					t.Errorf("light %v %d: muted is the same as not muted", light, size)
				}
			}
		}
	})

}

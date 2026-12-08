// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestBuiltInSounds(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-17 gensounds writes the embedded chime and bell byte for byte", func(t *testing.T) {
		out := t.TempDir()

		if code := run([]string{"-o", out}, io.Discard); code != 0 {
			t.Fatalf("gensounds -o %s: exit %d; want 0", out, code)
		}

		for _, sound := range []struct {
			name    string
			samples int // length × 22,050 Hz
		}{
			{"chime", 26460}, // 1.2 s
			{"bell", 39690},  // 1.8 s
		} {
			got, err := os.ReadFile(filepath.Join(out, sound.name+".wav"))
			if err != nil {
				t.Errorf("%s: gensounds wrote no file: %v", sound.name, err)
				continue
			}
			embedded, err := os.ReadFile(filepath.Join("..", "..", "internal", "alert", "sound", sound.name+".wav"))
			if err != nil {
				t.Errorf("%s: no embedded file: %v", sound.name, err)
				continue
			}
			if !bytes.Equal(got, embedded) {
				t.Errorf("%s: the generated file differs from the embedded one (run go generate ./...)", sound.name)
			}

			if want := 44 + 2*sound.samples; len(got) != want {
				t.Errorf("%s: %d bytes; want %d (44-byte header + %d 16-bit samples)", sound.name, len(got), want, sound.samples)
				continue
			}
			le := binary.LittleEndian
			header := []struct {
				field string
				got   any
				want  any
			}{
				{"chunk id", string(got[0:4]), "RIFF"},
				{"chunk size", le.Uint32(got[4:8]), uint32(len(got) - 8)},
				{"format", string(got[8:12]), "WAVE"},
				{"fmt id", string(got[12:16]), "fmt "},
				{"fmt size", le.Uint32(got[16:20]), uint32(16)},
				{"audio format (1 = PCM)", le.Uint16(got[20:22]), uint16(1)},
				{"channels", le.Uint16(got[22:24]), uint16(1)},
				{"sample rate", le.Uint32(got[24:28]), uint32(22050)},
				{"byte rate", le.Uint32(got[28:32]), uint32(44100)},
				{"block align", le.Uint16(got[32:34]), uint16(2)},
				{"bits per sample", le.Uint16(got[34:36]), uint16(16)},
				{"data id", string(got[36:40]), "data"},
				{"data size", le.Uint32(got[40:44]), uint32(2 * sound.samples)},
			}
			for _, h := range header {
				if h.got != h.want {
					t.Errorf("%s: header %s = %v; want %v", sound.name, h.field, h.got, h.want)
				}
			}

			peak := 0
			samples := make([]int, sound.samples)
			for i := range samples {
				samples[i] = int(int16(le.Uint16(got[44+2*i:])))
				peak = max(peak, samples[i], -samples[i])
			}
			if peak != 23197 {
				t.Errorf("%s: largest absolute sample %d; want 23197 (-3 dBFS)", sound.name, peak)
			}
			if first, last := samples[0], samples[len(samples)-1]; first != 0 || last != 0 {
				t.Errorf("%s: first sample %d, last sample %d; want 0 and 0", sound.name, first, last)
			}
		}
	})
}

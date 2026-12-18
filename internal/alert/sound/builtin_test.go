// SPDX-License-Identifier: MIT

package sound_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert/sound"
)

func TestBuiltInSounds(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-17 the built-in Sounds are made the same, byte for byte, on every OS", func(t *testing.T) {
		// chime and bell are the files AgentBell played before it made them (testdata); the short
		// Sounds (0.11.0) are pinned by their SHA-256, the same on every OS and CPU (INV-07).
		for _, tc := range []struct {
			name    string
			samples int // length × 22,050 Hz
			sha256  string
		}{
			{"chime", 26460, ""}, // 1.2 s
			{"bell", 39690, ""},  // 1.8 s
			{"ping", 9922, "3e145d6bb529d059"},
			{"blip", 6615, "2886eca0e5788c9f"},
			{"trill", 9922, "8ebd0e3e51bf08f7"},
			{"knock", 6615, "ee8f70e9d7c74015"},
			{"wood", 13230, "96555b51fb6544e8"},
		} {
			s, ok := sound.BuiltIn(tc.name)
			if !ok {
				t.Errorf("no built-in Sound %q", tc.name)
				continue
			}
			got := s.WAV
			if tc.sha256 == "" {
				want, err := os.ReadFile(filepath.Join("testdata", tc.name+".wav"))
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got, want) {
					t.Errorf("%s: differs from testdata/%s.wav", tc.name, tc.name)
				}
			} else if sum := sha256.Sum256(got); hex.EncodeToString(sum[:])[:16] != tc.sha256 {
				t.Errorf("%s: SHA-256 %s…; want %s…", tc.name, hex.EncodeToString(sum[:])[:16], tc.sha256)
			}
			if want := time.Duration(tc.samples) * time.Second / 22050; s.Duration != want {
				t.Errorf("%s: Duration %v; want %v", tc.name, s.Duration, want)
			}

			if want := 44 + 2*tc.samples; len(got) != want {
				t.Errorf("%s: %d bytes; want %d (44-byte header + %d 16-bit samples)", tc.name, len(got), want, tc.samples)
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
				{"data size", le.Uint32(got[40:44]), uint32(2 * tc.samples)},
			}
			for _, h := range header {
				if h.got != h.want {
					t.Errorf("%s: header %s = %v; want %v", tc.name, h.field, h.got, h.want)
				}
			}
			loudest := 0
			samples := make([]int, tc.samples)
			for i := range samples {
				samples[i] = int(int16(le.Uint16(got[44+2*i:])))
				loudest = max(loudest, samples[i], -samples[i])
			}
			if loudest != 23197 {
				t.Errorf("%s: largest absolute sample %d; want 23197 (-3 dBFS)", tc.name, loudest)
			}
			if first, last := samples[0], samples[len(samples)-1]; first != 0 || last != 0 {
				t.Errorf("%s: first sample %d, last sample %d; want 0 and 0", tc.name, first, last)
			}
		}
		if want := []string{"chime", "bell", "ping", "blip", "trill", "knock", "wood"}; !slices.Equal(sound.Names(), want) {
			t.Errorf("Names() = %q; want %q", sound.Names(), want)
		}
	})
}

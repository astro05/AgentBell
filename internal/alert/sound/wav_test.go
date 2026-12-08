// SPDX-License-Identifier: MIT

package sound_test

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert/sound"
)

// The format tags of a WAV file's fmt chunk.
const (
	formatPCM        = 1
	formatFloat      = 3
	formatExtensible = 0xFFFE
)

// wavSpec describes a WAV file for the test to build.
type wavSpec struct {
	format   uint16
	channels uint16
	rate     uint32
	bits     uint16
	length   time.Duration
	listTag  bool // a LIST chunk (odd-sized, so padded) between fmt and data
}

// wavFile writes spec as a WAV file of silence and returns its path.
func wavFile(t *testing.T, spec wavSpec) string {
	t.Helper()
	le := binary.LittleEndian
	blockAlign := spec.channels * spec.bits / 8
	byteRate := spec.rate * uint32(blockAlign)
	frames := uint32(spec.length.Seconds() * float64(spec.rate))
	dataSize := frames * uint32(blockAlign)

	var chunks []byte
	chunks = append(chunks, "fmt "...)
	fmtSize := uint32(16)
	if spec.format == formatExtensible {
		fmtSize = 40
	}
	chunks = le.AppendUint32(chunks, fmtSize)
	chunks = le.AppendUint16(chunks, spec.format)
	chunks = le.AppendUint16(chunks, spec.channels)
	chunks = le.AppendUint32(chunks, spec.rate)
	chunks = le.AppendUint32(chunks, byteRate)
	chunks = le.AppendUint16(chunks, blockAlign)
	chunks = le.AppendUint16(chunks, spec.bits)
	if spec.format == formatExtensible {
		chunks = le.AppendUint16(chunks, 22)        // size of the extension
		chunks = le.AppendUint16(chunks, spec.bits) // valid bits per sample
		chunks = le.AppendUint32(chunks, 0)         // channel mask
		// The sub-format GUID of PCM: its first two bytes are the real format tag.
		chunks = append(chunks, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x10, 0x00, 0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71)
	}
	if spec.listTag {
		chunks = append(chunks, "LIST"...)
		chunks = le.AppendUint32(chunks, 9)
		chunks = append(chunks, "INFOtitle"...)
		chunks = append(chunks, 0) // chunks are padded to an even size
	}
	chunks = append(chunks, "data"...)
	chunks = le.AppendUint32(chunks, dataSize)
	chunks = append(chunks, make([]byte, dataSize)...)

	file := append([]byte("RIFF"), le.AppendUint32(nil, uint32(4+len(chunks)))...)
	file = append(file, "WAVE"...)
	file = append(file, chunks...)
	path := filepath.Join(t.TempDir(), "sound.wav")
	if err := os.WriteFile(path, file, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFile(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-19 a WAV file's duration is read whatever its chunks and sample format", func(t *testing.T) {
		for name, spec := range map[string]wavSpec{
			"a LIST chunk before data": {formatPCM, 1, 22050, 16, 1000 * time.Millisecond, true},
			"8-bit":                    {formatPCM, 1, 8000, 8, 500 * time.Millisecond, false},
			"24-bit":                   {formatPCM, 1, 44100, 24, 750 * time.Millisecond, false},
			"24-bit, extensible fmt":   {formatExtensible, 2, 44100, 24, 400 * time.Millisecond, false},
			"32-bit float":             {formatFloat, 1, 44100, 32, 300 * time.Millisecond, false},
			"stereo 48 kHz":            {formatPCM, 2, 48000, 16, 2000 * time.Millisecond, false},
		} {
			path := wavFile(t, spec)

			s, err := sound.File(path)

			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			if diff := (s.Duration - spec.length).Abs(); diff > 10*time.Millisecond {
				t.Errorf("%s: duration %v; want %v ± 10 ms", name, s.Duration, spec.length)
			}
			if s.Name != path || s.Path != path || s.WAV != nil {
				t.Errorf("%s: got Name %q, Path %q, %d WAV bytes; want the file's path twice and no bytes", name, s.Name, s.Path, len(s.WAV))
			}
		}

		whole, err := os.ReadFile(wavFile(t, wavSpec{formatPCM, 1, 22050, 16, time.Second, false}))
		if err != nil {
			t.Fatal(err)
		}
		// A file cut short while it was copied: one second declared, half of it there.
		cut := filepath.Join(t.TempDir(), "cut.wav")
		if err := os.WriteFile(cut, whole[:44+22050], 0o644); err != nil {
			t.Fatal(err)
		}
		if s, err := sound.File(cut); err != nil || (s.Duration-500*time.Millisecond).Abs() > 10*time.Millisecond {
			t.Errorf("a file cut short: duration %v, error %v; want the 500 ms it really holds", s.Duration, err)
		}

		truncated := filepath.Join(t.TempDir(), "truncated.wav")
		if err := os.WriteFile(truncated, whole[:30], 0o644); err != nil { // ends inside the fmt chunk
			t.Fatal(err)
		}

		_, err = sound.File(truncated)

		var coded *sound.Error
		if !errors.As(err, &coded) || coded.Code != "E_SOUND_FILE" {
			t.Errorf("a truncated header: got %v; want an error with E_SOUND_FILE", err)
		}
	})
}

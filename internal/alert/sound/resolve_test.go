// SPDX-License-Identifier: MIT

package sound_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert/sound"
)

// sized returns a copy of the WAV file at path, made size bytes long.
func sized(t *testing.T, path string, size int64) string {
	t.Helper()
	whole, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(t.TempDir(), "sized.wav")
	if err := os.WriteFile(copied, whole, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(copied, size); err != nil {
		t.Fatal(err)
	}
	return copied
}

func TestResolve(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-18 a SoundRef gives its Sound, and chime when its file can't be used", func(t *testing.T) {
		const mebibyte = 1 << 20
		wav := wavFile(t, wavSpec{formatPCM, 1, 22050, 16, 700 * time.Millisecond, false})
		dir := t.TempDir()
		missing := filepath.Join(dir, "missing.wav")
		mp3 := filepath.Join(dir, "song.wav") // an MP3 under a WAV's name
		if err := os.WriteFile(mp3, append([]byte("ID3\x04\x00\x00\x00\x00\x00\x00\xff\xfb\x90\x00"), make([]byte, 4096)...), 0o644); err != nil {
			t.Fatal(err)
		}
		folder := filepath.Join(dir, "folder.wav")
		if err := os.Mkdir(folder, 0o755); err != nil {
			t.Fatal(err)
		}

		// Which SoundRef is in effect for an Event (its own, else sound.default) is the caller's
		// part: internal/alert/background_test.go.
		for _, tc := range []struct {
			name   string
			ref    string // the SoundRef in effect
			want   string // the Sound's name
			reason string // "": no error; else why the file wasn't used
		}{
			{"a valid WAV file", wav, wav, ""},
			{"bell", sound.Bell, sound.Bell, ""},
			{"chime", sound.Chime, sound.Chime, ""},
			{"a missing file", missing, sound.Chime, "file not found"},
			{"an MP3", mp3, sound.Chime, "not a WAV file"},
			{"a 50 MiB WAV", sized(t, wav, 50*mebibyte), sound.Chime, "larger than 10 MiB"},
			{"one byte over 10 MiB", sized(t, wav, 10*mebibyte+1), sound.Chime, "larger than 10 MiB"},
			{"a folder", folder, sound.Chime, "not a WAV file"},
		} {
			s, err := sound.Resolve(tc.ref)

			if s.Name != tc.want {
				t.Errorf("%s: resolved to %q; want %q", tc.name, s.Name, tc.want)
			}
			if s.Duration <= 0 || (s.WAV == nil) == (s.Path == "") {
				t.Errorf("%s: got a Sound of %v with %d bytes and path %q; want one a player can play", tc.name, s.Duration, len(s.WAV), s.Path)
			}
			if tc.reason == "" {
				if err != nil {
					t.Errorf("%s: %v; want no error", tc.name, err)
				}
				continue
			}
			var coded *sound.Error
			if !errors.As(err, &coded) || coded.Code != "E_SOUND_FILE" {
				t.Errorf("%s: got error %v; want one with E_SOUND_FILE", tc.name, err)
				continue
			}
			// The reason is for the log and for `test`: it never holds the user's path.
			if got := coded.Err.Error(); got != tc.reason || strings.Contains(err.Error(), dir) {
				t.Errorf("%s: the reason is %q (%v); want %q, without the path", tc.name, got, err, tc.reason)
			}
		}

		// A file of exactly 10 MiB is still used.
		limit := sized(t, wav, 10*mebibyte)
		if s, err := sound.Resolve(limit); err != nil || s.Name != limit {
			t.Errorf("a 10 MiB WAV: resolved to %q, error %v; want the file", s.Name, err)
		}
	})
}

// SPDX-License-Identifier: MIT

package sound_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert/sound"
)

func TestCached(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-20 a built-in Sound is written to the cache once, under its content hash", func(t *testing.T) {
		embedded, err := os.ReadFile(filepath.Join("testdata", "chime.wav"))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(embedded)
		chime, ok := sound.BuiltIn("chime")
		if !ok {
			t.Fatal(`no built-in Sound "chime"`)
		}

		cache := filepath.Join(t.TempDir(), "José Núñez", "cache") // doesn't exist yet
		want := filepath.Join(cache, "sounds", "chime-"+hex.EncodeToString(sum[:])[:12]+".wav")

		first, err := sound.Cached(chime, cache)
		if err != nil {
			t.Fatalf("first use: %v", err)
		}
		if first.Path != want {
			t.Fatalf("first use: Path %q; want %q", first.Path, want)
		}
		if got, err := os.ReadFile(first.Path); err != nil || !bytes.Equal(got, embedded) {
			t.Fatalf("first use: the cache file doesn't hold the embedded WAV (read error: %v)", err)
		}

		if runtime.GOOS != "windows" { // SPEC-001 §4.4: what AgentBell creates is private to the user
			for path, want := range map[string]fs.FileMode{cache: 0o700, filepath.Dir(want): 0o700, want: 0o600} {
				if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
					t.Errorf("%s: mode %v (error %v); want %v", path, info.Mode().Perm(), err, want)
				}
			}
		}

		// A second use must find the file, not write it again: a rewrite would reset this time.
		longAgo := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
		if err := os.Chtimes(want, longAgo, longAgo); err != nil {
			t.Fatal(err)
		}
		second, err := sound.Cached(chime, cache)
		if err != nil || second.Path != want {
			t.Fatalf("second use: Path %q, error %v; want %q", second.Path, err, want)
		}
		if info, err := os.Stat(want); err != nil || !info.ModTime().Equal(longAgo) {
			t.Errorf("second use wrote the cache file again (error: %v)", err)
		}

		// A file left by an older AgentBell has another hash in its name.
		older := filepath.Join(t.TempDir(), "cache")
		stale := filepath.Join(older, "sounds", "chime-0123456789ab.wav")
		if err := os.MkdirAll(filepath.Dir(stale), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(stale, []byte("an older chime"), 0o644); err != nil {
			t.Fatal(err)
		}
		current, err := sound.Cached(chime, older)
		if err != nil {
			t.Fatalf("with an older file: %v", err)
		}
		if got, err := os.ReadFile(current.Path); current.Path == stale || err != nil || !bytes.Equal(got, embedded) {
			t.Errorf("with an older file: Path %q doesn't hold the embedded WAV (read error: %v)", current.Path, err)
		}

		// A cache folder that can't be made: here, a regular file is in its place.
		blocked := filepath.Join(t.TempDir(), "cache")
		if err := os.WriteFile(blocked, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		var coded *sound.Error
		if _, err := sound.Cached(chime, blocked); !errors.As(err, &coded) || coded.Code != "E_SOUND_FAILED" {
			t.Errorf("a cache folder that can't be written: got %v; want an error with E_SOUND_FAILED", err)
		}
		if got := sound.Play(t.Context(), []sound.Player{neverPlays{}}, chime, blocked); got.Code != "E_SOUND_FAILED" || got.Err == nil {
			t.Errorf("playing without a cache: got code %q, error %v; want E_SOUND_FAILED and the cause", got.Code, got.Err)
		}

		// No cache folder at all (SPEC-001 EC-21): the same error, and nothing lands in the
		// current folder.
		here := t.TempDir()
		t.Chdir(here)
		if _, err := sound.Cached(chime, ""); !errors.Is(err, sound.ErrCache) || !errors.As(err, &coded) || coded.Code != "E_SOUND_FAILED" {
			t.Errorf("an unknown cache folder: got %v; want ErrCache with E_SOUND_FAILED", err)
		}
		if left, err := os.ReadDir(here); err != nil || len(left) != 0 {
			t.Errorf("an unknown cache folder: %d entries were written to the current folder (read error: %v); want none", len(left), err)
		}

		// Two users at once both get the complete file.
		shared := filepath.Join(t.TempDir(), "cache")
		var wg sync.WaitGroup
		for range 2 {
			wg.Go(func() {
				s, err := sound.Cached(chime, shared)
				if err != nil {
					t.Errorf("at once: %v", err)
					return
				}
				if got, err := os.ReadFile(s.Path); err != nil || !bytes.Equal(got, embedded) {
					t.Errorf("at once: %q doesn't hold the complete embedded WAV (read error: %v)", s.Path, err)
				}
			})
		}
		wg.Wait()
	})
}

// neverPlays is a player that needs a file and must not be reached without one.
type neverPlays struct{}

func (neverPlays) Name() string { return "never" }

func (neverPlays) Play(context.Context, sound.Sound) error {
	return errors.New("a player was started without a file to play")
}

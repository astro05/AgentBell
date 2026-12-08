// SPDX-License-Identifier: MIT

package sound

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// CodeSoundFailed is the code for a Sound that no player could play, or whose cache file
// couldn't be written (SPEC-Alert-001 §4.2).
const CodeSoundFailed = "E_SOUND_FAILED"

// ErrCache is the cause of a Sound that couldn't play because its cache file couldn't be written.
var ErrCache = errors.New("the Sound couldn't be written to the cache folder")

// Cached returns s with a Path a player can open. A built-in Sound is written, once, to
// <cacheDir>/sounds/<name>-<first 12 hex digits of its SHA-256>.wav; a Sound that already has a
// file is returned as it is. If the file can't be written, or cacheDir is "" (no cache folder),
// the error is an *Error with CodeSoundFailed that wraps ErrCache.
func Cached(s Sound, cacheDir string) (Sound, error) {
	if s.Path != "" {
		return s, nil
	}
	if cacheDir == "" { // no cache folder (SPEC-001 EC-21); "" must not turn into the current folder
		return Sound{}, &Error{Code: CodeSoundFailed, Err: fmt.Errorf("%w: the cache folder is unknown", ErrCache)}
	}
	sum := sha256.Sum256(s.WAV)
	dir := filepath.Join(cacheDir, "sounds")
	path := filepath.Join(dir, s.Name+"-"+hex.EncodeToString(sum[:])[:12]+".wav")
	if !holds(path, len(s.WAV)) {
		if err := writeOnce(dir, path, s.WAV); err != nil {
			return Sound{}, &Error{Code: CodeSoundFailed, Err: fmt.Errorf("%w: %w", ErrCache, err)}
		}
	}
	s.Path = path
	return s, nil
}

// holds reports whether path is a complete cache file. The name carries the content's hash and
// the file only ever appears whole (writeOnce), so its size is all that is left to check.
func holds(path string, size int) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() == int64(size)
}

// writeOnce puts data at path without any reader ever seeing part of a file: it writes a
// temporary file in dir, then gives it its name. Two processes may do this at once.
func writeOnce(dir, path string, data []byte) error {
	// 0700, and CreateTemp's 0600: what AgentBell creates is private to the user (SPEC-001 §4.4).
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) //nolint:errcheck // best effort; it is gone already after a rename
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	// A hard link never replaces an existing file, so a file another process has just written,
	// and may be playing, is left alone. (Replacing it fails that process's open on Windows.)
	if os.Link(tmp.Name(), path) == nil || holds(path, len(data)) {
		return nil
	}
	// No hard links here (FAT, some network folders), or a broken file is in the way.
	return os.Rename(tmp.Name(), path)
}

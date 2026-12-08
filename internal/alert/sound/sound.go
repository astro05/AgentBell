// SPDX-License-Identifier: MIT

// Package sound holds AgentBell's built-in Sounds, reads the user's own WAV files, and plays a
// Sound with each OS's own player (SPEC-Alert-001 §2.1, §3.1).
package sound

import (
	"context"
	"time"
)

// Sound is one clip a player can play.
type Sound struct {
	Name     string        // "chime", "bell", or the file path
	WAV      []byte        // built-ins: the embedded bytes; files: nil
	Path     string        // a file a player can open (the cache file for built-ins)
	Duration time.Duration // data chunk size ÷ byte rate
}

// Player plays a Sound with one of the OS's own facilities.
type Player interface {
	Name() string // "PlaySound", "afplay", "pw-play", "paplay", "aplay", "powershell.exe"
	// Play returns when the Sound has played. Its error carries platform.CodeDeadline if ctx
	// ended first.
	Play(ctx context.Context, s Sound) error
}

// CodeSoundFile is the code for a Sound file that is missing, too big or not a playable WAV
// (SPEC-Alert-001 §4.2).
const CodeSoundFile = "E_SOUND_FILE"

// Error is a failure with one of this module's stable codes, for the caller to log or show.
type Error struct {
	Code string
	Err  error
}

func (e *Error) Error() string { return e.Err.Error() + " (" + e.Code + ")" }

func (e *Error) Unwrap() error { return e.Err }

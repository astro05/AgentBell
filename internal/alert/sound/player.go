// SPDX-License-Identifier: MIT

package sound

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/astro05/AgentBell/internal/platform"
)

// The outcomes of playing a Sound, as the log names them.
const (
	OutcomePlayed = "sound-played" // in a Result, followed by ":" and the player's name
	OutcomeBeep   = "sound-beep"   // the Sound didn't play; Windows' default beep did
	OutcomeFailed = "sound-failed"
)

// Result is what playing a Sound came to. Outcome and Code go into the log as they are.
type Result struct {
	Outcome string // OutcomePlayed + ":<player>", OutcomeBeep or OutcomeFailed
	Player  string // the player that made the sound; "" when none did
	Code    string // "" when the Sound played, else why it didn't
	Err     error  // the cause behind Code, for a message to the user; never logged
}

// ErrBeep is what a player returns when it couldn't play the Sound and made the system's default
// beep instead. The user heard something, so no other player is tried.
var ErrBeep = errors.New("the system's default beep played instead of the Sound")

// inMemory marks a player that plays a built-in Sound from its bytes, and so needs no file.
type inMemory interface{ playsFromMemory() }

// playerGrace is how long past the clip's own length a player may run before it is killed.
const playerGrace = 2 * time.Second

// Play plays s with the first of players that can, writing a built-in Sound to cacheDir first
// when a player needs a file. A player that fails hands over to the next one. A player that is
// still running at clip length + 2 s, or when ctx ends, is killed.
func Play(ctx context.Context, players []Player, s Sound, cacheDir string) Result {
	cause := errors.New("no player is usable")
	for _, p := range players {
		playable := s
		if _, ok := p.(inMemory); !ok || s.WAV == nil {
			var err error
			if playable, err = Cached(s, cacheDir); err != nil {
				return Result{Outcome: OutcomeFailed, Code: CodeSoundFailed, Err: err}
			}
		}
		capped, cancel := context.WithTimeout(ctx, s.Duration+playerGrace)
		err := p.Play(capped, playable)
		cancel()
		switch {
		case err == nil:
			return Result{Outcome: OutcomePlayed + ":" + p.Name(), Player: p.Name()}
		case errors.Is(err, ErrBeep):
			return Result{Outcome: OutcomeBeep, Player: p.Name(), Code: CodeSoundFailed, Err: err}
		}
		var coded *platform.Error
		if errors.As(err, &coded) && coded.Code == platform.CodeDeadline {
			// The Sound may well have played: PipeWire's player can hang after the last sample.
			// Trying the next player would play it twice.
			return Result{Outcome: OutcomeFailed, Code: platform.CodeDeadline, Err: err}
		}
		cause = fmt.Errorf("%s: %w", p.Name(), err)
	}
	return Result{Outcome: OutcomeFailed, Code: CodeSoundFailed, Err: cause}
}

// program is a player that is a program on PATH. It gets the Sound's file as its last argument.
type program struct {
	name string
	argv []string // the program's path, then the arguments before the file
}

func (p program) Name() string { return p.name }

func (p program) Play(ctx context.Context, s Sound) error {
	argv := append(append([]string{}, p.argv...), s.Path)
	code, err := platform.RunBounded(ctx, argv, platform.RunOptions{})
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("%s exited with code %d", p.name, code)
	}
	return nil
}

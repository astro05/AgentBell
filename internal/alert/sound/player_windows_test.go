// SPDX-License-Identifier: MIT

package sound_test

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert/sound"
)

// The flags of PlaySoundW and MessageBeep, as the Windows SDK defines them.
const (
	sndSync      = 0x0000
	sndNoDefault = 0x0002
	sndMemory    = 0x0004
	sndFilename  = 0x00020000
	mbOK         = 0x0000
)

// playSoundCall is one call of the fake PlaySoundW.
type playSoundCall struct {
	memory []byte
	file   string
	flags  uint32
}

func TestWindowsPlayer(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-26 PlaySound plays from memory or a file, and beeps when it fails", func(t *testing.T) {
		chime, ok := sound.BuiltIn("chime")
		if !ok {
			t.Fatal(`no built-in Sound "chime"`)
		}
		own := sound.Sound{Name: `C:\sounds\own.wav`, Path: `C:\sounds\own.wav`, Duration: time.Second}
		cache := t.TempDir()

		var calls []playSoundCall
		var beeps []uint32
		works := true
		player := sound.NewPlaySound(
			func(memory []byte, file string, flags uint32) bool {
				calls = append(calls, playSoundCall{memory, file, flags})
				return works
			},
			func(kind uint32) bool {
				beeps = append(beeps, kind)
				return true
			},
		)

		got := sound.Play(t.Context(), []sound.Player{player}, chime, cache)

		if got.Outcome != "sound-played:PlaySound" || got.Code != "" {
			t.Errorf("a built-in Sound: got outcome %q, code %q; want sound-played:PlaySound and no code", got.Outcome, got.Code)
		}
		if len(calls) != 1 || !bytes.Equal(calls[0].memory, chime.WAV) || calls[0].file != "" || calls[0].flags != sndMemory|sndSync|sndNoDefault {
			t.Errorf("a built-in Sound: PlaySoundW calls %+v; want one, with the embedded bytes and SND_MEMORY|SND_SYNC|SND_NODEFAULT", summary(calls))
		}
		if written, _ := filepath.Glob(filepath.Join(cache, "*")); len(written) != 0 {
			t.Errorf("a built-in Sound played from memory wrote cache files: %v", written)
		}

		calls = nil
		got = sound.Play(t.Context(), []sound.Player{player}, own, cache)

		if got.Outcome != "sound-played:PlaySound" || got.Code != "" {
			t.Errorf("a file: got outcome %q, code %q; want sound-played:PlaySound and no code", got.Outcome, got.Code)
		}
		if len(calls) != 1 || calls[0].memory != nil || calls[0].file != own.Path || calls[0].flags != sndFilename|sndSync|sndNoDefault {
			t.Errorf("a file: PlaySoundW calls %+v; want one, with the path and SND_FILENAME|SND_SYNC|SND_NODEFAULT", summary(calls))
		}
		if len(beeps) != 0 {
			t.Errorf("MessageBeep was called %d times while PlaySoundW worked", len(beeps))
		}

		works = false
		got = sound.Play(t.Context(), []sound.Player{player}, chime, cache)

		if got.Outcome != "sound-beep" || got.Code != "E_SOUND_FAILED" {
			t.Errorf("PlaySoundW fails: got outcome %q, code %q; want sound-beep with E_SOUND_FAILED", got.Outcome, got.Code)
		}
		if len(beeps) != 1 || beeps[0] != mbOK {
			t.Errorf("PlaySoundW fails: MessageBeep calls %v; want one MessageBeep(MB_OK)", beeps)
		}

		// A Sound still playing at the deadline: PlaySoundW can't be interrupted, so the player
		// returns without it.
		blocked := make(chan struct{})
		defer close(blocked)
		stuck := sound.NewPlaySound(
			func([]byte, string, uint32) bool { <-blocked; return true },
			func(uint32) bool { return true },
		)
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		started := time.Now()
		got = sound.Play(ctx, []sound.Player{stuck}, chime, cache)
		if took := time.Since(started); got.Code != "E_DEADLINE" || took > 600*time.Millisecond {
			t.Errorf("a Sound past its deadline: code %q after %v; want E_DEADLINE within 500 ms of the deadline", got.Code, took)
		}
	})
}

// summary shows the calls without their megabyte of samples.
func summary(calls []playSoundCall) []string {
	var lines []string
	for _, c := range calls {
		lines = append(lines, fmt.Sprintf("{%d bytes, file %q, flags %#x}", len(c.memory), c.file, c.flags))
	}
	return lines
}

// SPDX-License-Identifier: MIT

package sound_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert/sound"
)

func TestPlay(t *testing.T) {
	chime, ok := sound.BuiltIn("chime")
	if !ok {
		t.Fatal(`no built-in Sound "chime"`)
	}

	t.Run("SPEC-Alert-001-AC-22 a player that fails at once hands over to the next one", func(t *testing.T) {
		cache := t.TempDir()
		file, err := sound.Cached(chime, cache)
		if err != nil {
			t.Fatal(err)
		}

		lookPath, ran := fakePlayers(t, "pw-play=fail,paplay=ok,aplay=ok")
		got := sound.Play(t.Context(), sound.Select(linuxWithEveryServer(lookPath)), chime, cache)

		if got.Outcome != "sound-played:paplay" || got.Code != "" {
			t.Errorf("pw-play fails, paplay works: got outcome %q, code %q; want sound-played:paplay and no code", got.Outcome, got.Code)
		}
		if want := []string{"pw-play " + file.Path, "paplay " + file.Path}; !slices.Equal(ran(), want) {
			t.Errorf("pw-play fails, paplay works: the players ran as %q; want %q", ran(), want)
		}

		lookPath, ran = fakePlayers(t, "pw-play=fail,paplay=fail,aplay=fail")
		got = sound.Play(t.Context(), sound.Select(linuxWithEveryServer(lookPath)), chime, cache)

		if got.Code != "E_SOUND_FAILED" {
			t.Errorf("every player fails: got outcome %q, code %q; want code E_SOUND_FAILED", got.Outcome, got.Code)
		}
		if want := []string{"pw-play " + file.Path, "paplay " + file.Path, "aplay " + file.Path}; !slices.Equal(ran(), want) {
			t.Errorf("every player fails: the players ran as %q; want all three in order, %q", ran(), want)
		}
	})

	t.Run("SPEC-Alert-001-AC-23 a player that hangs is killed with its child, and no other player is tried", func(t *testing.T) {
		if chime.Duration != 1200*time.Millisecond {
			t.Fatalf("the chime lasts %v; this test needs the 1.2 s Sound", chime.Duration)
		}
		beats := t.TempDir()
		t.Setenv(beatsVar, beats)
		lookPath, ran := fakePlayers(t, "pw-play=hang,paplay=ok,aplay=ok")
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second) // only so a broken cap can't hang the test
		defer cancel()

		started := time.Now()
		got := sound.Play(ctx, sound.Select(linuxWithEveryServer(lookPath)), chime, t.TempDir())
		took := time.Since(started)

		if took < 3200*time.Millisecond || took > 3700*time.Millisecond {
			t.Errorf("playing took %v; want pw-play given 3.2 s (1.2 s + 2 s) and killed by 3.7 s", took)
		}
		if got.Code != "E_DEADLINE" {
			t.Errorf("got outcome %q, code %q; want code E_DEADLINE", got.Outcome, got.Code)
		}
		if names := ran(); len(names) != 1 || !strings.HasPrefix(names[0], "pw-play ") {
			t.Errorf("the players ran as %q; want pw-play only", names)
		}
		if beat(beats, "pw-play") == "" || beat(beats, "pw-play-child") == "" {
			t.Fatal("pw-play and its child never both started")
		}
		// SIGKILL is only queued: Play waits for pw-play itself, not for its child, and on a busy
		// runner the child's last beat (a write already under way) can land just after Play
		// returns. Let the killed group settle before reading; a live process still beats every 20 ms.
		time.Sleep(100 * time.Millisecond)
		player, child := beat(beats, "pw-play"), beat(beats, "pw-play-child")
		time.Sleep(200 * time.Millisecond) // ten heartbeats, if either were alive
		if now := beat(beats, "pw-play"); now != player {
			t.Errorf("pw-play is still alive (heartbeat %s → %s)", player, now)
		}
		if now := beat(beats, "pw-play-child"); now != child {
			t.Errorf("pw-play's child is still alive (heartbeat %s → %s)", child, now)
		}
	})
}

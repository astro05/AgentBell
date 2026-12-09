// SPDX-License-Identifier: MIT

package alert

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
)

// The Cooldown keeps two small files per key in <state>/cooldown (SPEC-Alert-001 D2, §3.3):
// <key>.last, the time of the key's last Alert, and <key>.lock, held while one call decides.
const (
	// lockFresh is how long a lock counts as held. Twin calls arrive within milliseconds of each
	// other; a lock older than this was left behind by a process that was killed.
	lockFresh = 2 * time.Second
	// Files that nothing has touched for cooldownKeep are cleared away after an Alert: at most
	// cooldownClear of the cooldownLook files that the call looks at.
	cooldownKeep  = 24 * time.Hour
	cooldownClear = 50
	cooldownLook  = 200
)

// cooldownKey names the files of one Agent's session. A session id comes from the Agent's
// payload or environment, so the name is a hash of it, never the id itself.
func cooldownKey(agent, session string) string {
	sum := sha256.Sum256([]byte(agent + "\x00" + session))
	return hex.EncodeToString(sum[:])[:16]
}

// cooldown applies the Cooldown to r. It returns "" when the Alert goes ahead, which it then
// has on record, and else the outcome to skip it with: an Alert for the same Agent and session
// was given less than cooldownSeconds ago, or a twin call is deciding right now.
//
// It never waits, and it fails open: when the state can't be read or written, the Alert goes
// ahead. A missed Alert costs the user more than a doubled one.
func cooldown(env cli.Env, r Request) Outcome {
	window := time.Duration(env.Config.CooldownSeconds) * time.Second
	if window <= 0 || env.Dirs.State == "" {
		return ""
	}
	dir := filepath.Join(env.Dirs.State, "cooldown")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}

	key := filepath.Join(dir, cooldownKey(r.Agent, r.Session))
	lock, last := key+".lock", key+".last"
	switch held, err := takeLock(lock); {
	case held:
		defer os.Remove(lock) //nolint:errcheck // one left behind is cleared away by a later call
	case err == nil:
		return OutcomeSkippedDuplicate
	}
	// Without the lock (it couldn't be taken, for a reason other than a twin call holding it) the
	// last Alert's time still decides: a twin call that has just let go of its lock, which is
	// what such a failure most often is on Windows, wrote that time before it let go.

	now := env.Now()
	if text, err := os.ReadFile(last); err == nil {
		if ms, err := strconv.ParseInt(string(text), 10, 64); err == nil {
			// A last Alert in the future means the clock was set back: that holds nothing up.
			if since := now.Sub(time.UnixMilli(ms)); since >= 0 && since < window {
				return OutcomeSkippedCooldown
			}
		}
	}
	// Written whole and then renamed: a reader never sees half a time.
	whole := last + ".new"
	if err := os.WriteFile(whole, []byte(strconv.FormatInt(now.UnixMilli(), 10)), 0o600); err == nil {
		if err := os.Rename(whole, last); err != nil {
			_ = os.Remove(whole)
		}
	}
	clearOld(dir)
	return ""
}

// takeLock creates the lock file, which only one of several calls at the same moment can do.
// held is false when another call holds it. A lock that was left behind is removed first.
func takeLock(lock string) (held bool, err error) {
	var denied error
	for range 3 {
		f, err := os.OpenFile(lock, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			_ = f.Close()
			return true, nil
		}
		if errors.Is(err, fs.ErrPermission) {
			// Windows answers this while the lock's holder is removing it. Once more, then.
			denied = err
			continue
		}
		if !errors.Is(err, fs.ErrExist) {
			return false, err
		}
		info, err := os.Stat(lock)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue // its holder has just decided: this call will find what it decided
		case errors.Is(err, fs.ErrPermission):
			denied = err
			continue
		case err != nil:
			return false, err
		}
		denied = nil
		if fresh(info) {
			return false, nil
		}
		// Left behind. It is moved away under a name of this process's own and looked at again
		// there: a twin call may have cleared it and put its own lock in that place meanwhile,
		// and taking that one away would let both calls through.
		mine := lock + "." + strconv.Itoa(os.Getpid())
		switch err := os.Rename(lock, mine); {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return false, err
		}
		info, err = os.Stat(mine)
		_ = os.Remove(mine)
		if err == nil && fresh(info) {
			return false, nil // it was the twin's: that call alerts
		}
	}
	return false, denied
}

// fresh reports whether a lock file is one that a call holds right now. Its age is the file
// system's time against the real clock, not the clock of the Alert: both come from the machine
// itself. A time well in the future is no fresh lock either: the clock was set back since.
func fresh(lock fs.FileInfo) bool {
	age := time.Since(lock.ModTime())
	return age < lockFresh && age > -lockFresh
}

// clearOld removes files of the Cooldown that nothing has touched for a day, some at a time, so
// that the folder doesn't grow with every session an Agent ever had. It looks at cooldownLook
// files a call, however many there are: an Alert doesn't pay for a full folder.
func clearOld(dir string) {
	f, err := os.Open(dir)
	if err != nil {
		return
	}
	entries, _ := f.ReadDir(cooldownLook) // what it could read is what is looked at
	_ = f.Close()
	cleared := 0
	for _, entry := range entries {
		if cleared == cooldownClear {
			return
		}
		info, err := entry.Info()
		if err != nil || entry.IsDir() || time.Since(info.ModTime()) < cooldownKeep {
			continue
		}
		if os.Remove(filepath.Join(dir, entry.Name())) == nil {
			cleared++
		}
	}
}

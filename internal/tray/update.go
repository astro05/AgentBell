// SPDX-License-Identifier: MIT

package tray

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// notifiedFile holds the tag of the release whose Desktop notification was last shown (§3.3).
const notifiedFile = "update-notified"

// updateTo is what the Update notice calls its action, in the menu and in the notification.
func updateTo(tag string) string { return "Update to " + tag }

// askLatest asks for a newer release when it is time to (D29): when the Tray starts and every
// askEvery after, while update.check is on. The answer comes in a goroutine of its own, so the
// menu never waits for the network. s.mu is held.
func (s *state) askLatest(at time.Time) {
	latest := s.t.deps.Latest
	if latest == nil {
		return
	}
	if !s.config.Update.Check {
		s.newer, s.askedAt = "", time.Time{} // turned on again, it asks at once
		return
	}
	if s.asking || (!s.askedAt.IsZero() && at.Sub(s.askedAt) < askEvery) {
		return
	}
	s.asking, s.askedAt = true, at
	go func() {
		tag := latest(s.ctx, s.env)
		s.mu.Lock()
		s.asking = false
		if !s.config.Update.Check {
			tag = "" // turned off while the answer was on its way
		}
		changed := tag != s.newer
		s.newer = tag
		notify := tag != "" && s.config.DesktopNotification.Enabled
		s.mu.Unlock()
		if notify {
			s.notifyUpdate(tag)
		}
		if changed && s.host != nil {
			s.poll()
			s.host.Show(s.look())
		}
	}()
}

// notifyUpdate shows the Desktop notification of the release tag, once: a Tray that starts
// again shows none for the same release.
func (s *state) notifyUpdate(tag string) {
	notify := s.t.deps.Notify
	if notify == nil {
		return
	}
	path := filepath.Join(dirOf(s.env.Dirs), notifiedFile)
	if b, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(b)) == tag {
		return
	}
	notify(s.ctx, s.env, "AgentBell "+tag+" is available", "Open the tray menu and choose "+updateTo(tag)+".")
	_ = os.WriteFile(path, []byte(tag+"\n"), 0o600)
}

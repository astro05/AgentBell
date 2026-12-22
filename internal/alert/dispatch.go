// SPDX-License-Identifier: MIT

package alert

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/astro05/AgentBell/internal/alert/desktop"
	"github.com/astro05/AgentBell/internal/alert/sound"
	"github.com/astro05/AgentBell/internal/applog"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
)

// Alert's Silent commands.
const (
	cmdNotify = "notify"
	cmdAlert  = "_alert" // internal: the background alert process
	logAlert  = "alert"  // what the log calls it (as the shell does: a Hidden command without its "_")
)

// The codes Alert writes to the log (SPEC-Alert-001 §4.2).
const (
	codeNotifyInput  = "E_NOTIFY_INPUT"  // a flag value, argument or payload that can't be used
	codePayloadLimit = "E_PAYLOAD_LIMIT" // stdin didn't end in time, or holds too much
	codeNoPlayer     = "E_NO_PLAYER"     // the Sound is wanted and no player is usable
	codeInternal     = "E_INTERNAL"      // a programming mistake (SPEC-001 §4.2)
)

// Dispatch starts the background alert process for r, writes one log record (cmd=notify), and
// returns. It never panics and never waits for a player.
func (a *Alerter) Dispatch(_ context.Context, env cli.Env, r Request) Outcome {
	return a.give(env, r, "", env.Now())
}

// give is Dispatch for notify, which started earlier and may have ignored part of its input:
// ignored is that input's code. The one record carries it, at level warn, unless giving the
// Alert has a code of its own to report.
func (a *Alerter) give(env cli.Env, r Request, ignored string, started time.Time) (outcome Outcome) {
	defer func() {
		if v := recover(); v != nil { // INV-01: a Hook must never see AgentBell fail
			outcome = OutcomeFailed
			env.Log.Write(applog.Record{
				Level:      applog.Error,
				Cmd:        cmdNotify,
				Agent:      r.Agent,
				Event:      string(r.Event),
				Outcome:    fmt.Sprintf("panic: %v\n%s", v, debug.Stack()), // as the shell logs one
				Code:       codeInternal,
				DurationMs: env.Now().Sub(started).Milliseconds(),
			})
		}
	}()
	outcome, code := a.dispatch(env, r)
	if code == "" {
		code = ignored
	}
	logOutcome(env, cmdNotify, r, string(outcome), code, started)
	return outcome
}

func (a *Alerter) dispatch(env cli.Env, r Request) (Outcome, string) {
	// The Session state is written first, whatever the settings then decide (D19): the Tray
	// shows what the Agent does, not what was heard. running ends there (D18).
	o := a.originOf(env, r.Folder)
	var focus FocusTarget
	if r.Agent != "" {
		focus = a.focusTarget(env, r.Process)
		o = o.in(focus)
	}
	session := a.recordSession(env, r, o, focus, env.Now())
	if r.Event == EventRunning {
		return OutcomeRecorded, ""
	}

	// The settings come first, in this order (§3.1): a skipped Alert rings no bell and starts
	// nothing.
	c := env.Config
	wantSound, wantNotification := c.Sound.Enabled, c.DesktopNotification.Enabled
	wantPhone := a.deps.Phone != nil && c.PhoneWants(string(r.Event)) // D27
	switch {
	case !eventOn(env, r.Event):
		return OutcomeSkippedEventOff, ""
	case c.Agents[r.Agent].Muted, ReadMute(env.Dirs, env.Now()).Muted(o.place, env.Now()):
		// A Mute of everything or of this place (D23) is checked before the Cooldown, so a
		// muted Event doesn't hold the next Alert up.
		return OutcomeSkippedMuted, ""
	case !wantSound && !wantNotification && !wantPhone:
		return OutcomeSkippedDisabled, ""
	}

	// Then the Cooldown: an Alert it lets through is on record from here on, whatever becomes
	// of it below.
	if skipped := cooldown(env, r); skipped != "" {
		return skipped, ""
	}

	args := []string{cmdAlert, "--agent", r.Agent, "--event", string(r.Event)}
	if wantNotification && r.Event == EventWaiting {
		// Cut here, to what a notification shows: a long Message never travels.
		if message := desktop.Message(r.Message); message != "" {
			args = append(args, "--message", message)
		}
	}
	if wantNotification || wantPhone {
		// Only the foreground knows the Agent's folder and terminal (D13); neither is logged.
		// A Phone alert names the project too (D27), and never gets the Message.
		args = append(args, o.args()...)
	}
	if wantNotification && session != "" {
		args = append(args, "--session", session) // a click goes to it (D25)
	}
	if wantSound {
		if ref, ok := c.ProjectSound(o.folder); ok { // D24: the project's Sound comes first
			args = append(args, "--sound", string(ref))
		}
	}
	code := ""
	if wantSound && len(a.deps.Players(env)) == 0 {
		// Only the foreground has the Agent's terminal, so the bell rings here (D6). The
		// background process is then left with the Desktop notification and the Phone alert, if
		// one is wanted.
		rang := a.bell()
		switch {
		case wantNotification || wantPhone:
			code = codeNoPlayer
			args = append(args, "--no-sound")
		case rang:
			return OutcomeBell, codeNoPlayer
		default:
			return OutcomeSilent, codeNoPlayer
		}
	}
	self, err := os.Executable()
	if err == nil {
		err = a.start(append([]string{self}, args...), nil)
	}
	if err != nil {
		return OutcomeFailed, platform.CodeProcessStart
	}
	return OutcomeHandedOff, code
}

// eventOn reports whether the user wants Alerts for e (events.<event>).
func eventOn(env cli.Env, e Event) bool {
	on := env.Config.Events
	switch e {
	case EventDone:
		return on.Done
	case EventWaiting:
		return on.Waiting
	case EventError:
		return on.Error
	}
	return true
}

// soundRef is the SoundRef in effect for e (SPEC-Alert-001 §3.1 Sound resolution): the one the
// user gave e itself, else the default Sound the user chose, else e's Event default Sound. The
// config package keeps the rule, so that `config get` shows the same.
func soundRef(env cli.Env, e Event) string { return string(env.Config.EventSound(string(e))) }

// resolveSound is the Sound to play for e and, for a file that can't be used, the error that
// says why: e's Event default Sound plays instead (REQ-Alert-002). A Project Sound, when there is
// one, comes before the rest (D24).
func resolveSound(env cli.Env, e Event, projectSound string) (sound.Sound, error) {
	ref := projectSound
	if ref == "" {
		ref = soundRef(env, e)
	}
	s, unusable := sound.Resolve(ref)
	if unusable != nil {
		s, _ = sound.BuiltIn(string(env.Config.EventDefaultSound(string(e))))
	}
	return s, unusable
}

// logOutcome writes the record of a notify run (cmd: cmdNotify) or of a background alert
// (logAlert). outcome is an Outcome, or what sound.Play reported.
func logOutcome(env cli.Env, cmd string, r Request, outcome, code string, started time.Time) {
	level := applog.Error
	switch code {
	case "":
		level = applog.Info
	case codeNotifyInput, codePayloadLimit, sound.CodeSoundFile: // the Alert went ahead
		level = applog.Warn
	}
	if outcome == outcomePhoneFailed && code != codeInternal {
		level = applog.Warn // D27: a Phone alert that didn't go leaves the rest of the Alert as it is
	}
	env.Log.Write(applog.Record{
		Level:      level,
		Cmd:        cmd,
		Agent:      r.Agent,
		Event:      string(r.Event),
		Outcome:    outcome,
		Code:       code,
		DurationMs: env.Now().Sub(started).Milliseconds(),
	})
}

// soundRefValid reports whether ref, as _alert gets it with --sound, is "" (none), a built-in
// Sound, or the full path of a .wav file: nothing else is played.
func soundRefValid(ref string) bool {
	if ref == "" {
		return true
	}
	if _, ok := sound.BuiltIn(ref); ok {
		return true
	}
	return filepath.IsAbs(ref) && strings.EqualFold(filepath.Ext(ref), ".wav")
}

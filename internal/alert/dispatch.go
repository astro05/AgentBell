// SPDX-License-Identifier: MIT

package alert

import (
	"context"
	"fmt"
	"os"
	"runtime/debug"
	"time"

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
	if len(a.deps.Players(env)) == 0 {
		// Only the foreground has the Agent's terminal, so the bell rings here (D6). With no
		// player there is nothing for a background process to do.
		if a.bell() {
			return OutcomeBell, codeNoPlayer
		}
		return OutcomeSilent, codeNoPlayer
	}
	self, err := os.Executable()
	if err == nil {
		err = a.start([]string{self, cmdAlert, "--agent", r.Agent, "--event", string(r.Event)}, nil)
	}
	if err != nil {
		return OutcomeFailed, platform.CodeProcessStart
	}
	return OutcomeHandedOff, ""
}

// logOutcome writes the record of a notify run (cmd: cmdNotify) or of a background alert
// (logAlert). outcome is an Outcome, or what sound.Play reported.
func logOutcome(env cli.Env, cmd string, r Request, outcome, code string, started time.Time) {
	level := applog.Error
	switch code {
	case "":
		level = applog.Info
	case codeNotifyInput, codePayloadLimit: // the Alert went ahead
		level = applog.Warn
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

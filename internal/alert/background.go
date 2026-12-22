// SPDX-License-Identifier: MIT

package alert

import (
	"context"
	"flag"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"github.com/astro05/AgentBell/internal/alert/desktop"
	"github.com/astro05/AgentBell/internal/alert/sound"
	"github.com/astro05/AgentBell/internal/cli"
)

// alertDeadline is how long the background alert process may run (SPEC-Alert-001 INV-03). Its
// players and notifiers are killed with their process trees when it ends (platform.RunBounded).
const alertDeadline = 5 * time.Second

// alertCommand is the background alert process: `notify` starts it detached and exits, and this
// plays the Sound and shows the Desktop notification. It is internal, and may change in any
// release: both processes always come from the same binary.
func (a *Alerter) alertCommand() cli.Command {
	var agent, event, message string
	var o origin
	var noSound bool
	var projectSound, session string
	return cli.Command{
		Name: cmdAlert,
		Flags: func(fs *flag.FlagSet) {
			fs.StringVar(&agent, "agent", "", "")
			fs.StringVar(&event, "event", "", "")
			fs.StringVar(&message, "message", "", "")
			fs.StringVar(&o.project, "project", "", "")
			fs.StringVar(&o.terminal, "terminal", "", "")
			fs.StringVar(&o.place, "place", "", "")
			fs.BoolVar(&noSound, "no-sound", false, "")
			fs.StringVar(&projectSound, "sound", "", "")
			fs.StringVar(&session, "session", "", "")
		},
		Silent: true,
		Hidden: true,
		Run: func(ctx context.Context, env cli.Env, _ []string) error {
			// notify sends an Agent ID or "", and an Event. Anything else was typed by hand, and
			// is refused: no free text gets into the log this way. The Message and the project are
			// free text, and go to the notification only; the terminal and the place are not.
			e, ok := ParseEvent(event)
			if !ok || (agent != "" && !validAgentID(agent)) || !o.valid() || !soundRefValid(projectSound) || (session != "" && !IsSessionKey(session)) {
				return cli.UsageError("_alert is started by notify, with the Agent and Event of the Alert")
			}
			a.alert(ctx, env, Request{Agent: agent, Event: e, Message: message}, o, !noSound, projectSound, session)
			return nil
		},
	}
}

// alert gives the Alert for r: the Sound, unless the foreground's bell already stood in for it
// (withSound false), the Desktop notification and the Phone alert (D27). They run side by side,
// so a slow one doesn't hold up the others, and each writes a log record of its own (cmd=alert).
// projectSound is the Project Sound of the Alert's folder, which comes first (D24); "" for none.
// session is the Session key a click on the notification goes to (D25); "" for none.
func (a *Alerter) alert(ctx context.Context, env cli.Env, r Request, o origin, withSound bool, projectSound, session string) {
	started := env.Now()
	ctx, cancel := context.WithTimeout(ctx, a.deadline)
	defer cancel()

	var writing sync.Mutex
	record := func(outcome, code string) {
		writing.Lock()
		defer writing.Unlock()
		logOutcome(env, logAlert, r, outcome, code, started)
	}
	var parts sync.WaitGroup
	part := func(run func() (outcome, code string)) {
		parts.Go(func() {
			defer func() {
				if v := recover(); v != nil { // INV-01: this process never shows a failure
					record(fmt.Sprintf("panic: %v\n%s", v, debug.Stack()), codeInternal)
				}
			}()
			record(run())
		})
	}

	if withSound && env.Config.Sound.Enabled {
		part(func() (string, string) {
			// A file that can't be used is not the end of the Alert: the Event default Sound plays
			// instead, and the one record says so, unless playing has a failure of its own to report.
			s, unusable := resolveSound(env, r.Event, projectSound)
			played := sound.Play(ctx, a.deps.Players(env), s, env.Dirs.Cache)
			if played.Code == "" && unusable != nil {
				return played.Outcome, sound.CodeSoundFile
			}
			return played.Outcome, played.Code
		})
	}
	if env.Config.DesktopNotification.Enabled {
		part(func() (string, string) {
			title, body := desktop.Text(kindOf(r.Event), a.displayName(r.Agent), o.shown(), r.Message)
			shown := desktop.Show(ctx, a.deps.Notifiers(env), Notification{Key: o.key(r.Agent), Title: title, Body: body, Session: session})
			return shown.Outcome, shown.Code // why it failed stays out of the log: a notifier's own words
		})
	}
	if a.deps.Phone != nil && env.Config.PhoneWants(string(r.Event)) {
		part(func() (string, string) {
			// The Agent's display name and the project's name, nothing else of the Request (D27).
			return a.deps.Phone(ctx, env, PhoneAlert{Event: r.Event, Agent: a.displayName(r.Agent), Project: o.project})
		})
	}
	parts.Wait()
}

// outcomePhoneFailed is what Deps.Phone reports of a Phone alert that didn't go (SPEC-Alert-002).
const outcomePhoneFailed = "phone-failed"

// kindOf is what a Desktop notification for e is about.
func kindOf(e Event) desktop.Kind {
	switch e {
	case EventWaiting:
		return desktop.Waiting
	case EventError:
		return desktop.Error
	}
	return desktop.Done
}

// displayName is how a Desktop notification names the Agent called id: as its Integration does,
// else by the ID, and an Alert without an Agent by AgentBell's own name.
func (a *Alerter) displayName(id string) string {
	if m := a.mapper(id); m != nil && m.AgentName() != "" {
		return m.AgentName()
	}
	if id != "" {
		return id
	}
	return "AgentBell"
}

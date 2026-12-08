// SPDX-License-Identifier: MIT

package alert

import (
	"context"
	"flag"
	"time"

	"github.com/astro05/AgentBell/internal/alert/sound"
	"github.com/astro05/AgentBell/internal/cli"
)

// alertDeadline is how long the background alert process may run (SPEC-Alert-001 INV-03). Its
// players are killed with their process trees when it ends (platform.RunBounded).
const alertDeadline = 5 * time.Second

// alertCommand is the background alert process: `notify` starts it detached and exits, and this
// plays the Sound. It is internal, and may change in any release: both processes always come
// from the same binary.
func (a *Alerter) alertCommand() cli.Command {
	var agent, event string
	return cli.Command{
		Name: cmdAlert,
		Flags: func(fs *flag.FlagSet) {
			fs.StringVar(&agent, "agent", "", "")
			fs.StringVar(&event, "event", "", "")
		},
		Silent: true,
		Hidden: true,
		Run: func(ctx context.Context, env cli.Env, _ []string) error {
			// notify sends an Agent ID or "", and an Event. Anything else was typed by hand, and
			// is refused: no free text gets into the log this way.
			e, ok := ParseEvent(event)
			if !ok || (agent != "" && !validAgentID(agent)) {
				return cli.UsageError("_alert is started by notify, with the Agent and Event of the Alert")
			}
			a.alert(ctx, env, Request{Agent: agent, Event: e})
			return nil
		},
	}
}

// alert gives the Alert for r and writes its log record (cmd=alert).
func (a *Alerter) alert(ctx context.Context, env cli.Env, r Request) {
	started := env.Now()
	ctx, cancel := context.WithTimeout(ctx, a.deadline)
	defer cancel()

	// Which Sound an Event gets comes with the configuration; until then it is the default one.
	chime, _ := sound.BuiltIn(sound.Chime)
	played := sound.Play(ctx, a.deps.Players(env), chime, env.Dirs.Cache)
	logOutcome(env, logAlert, r, played.Outcome, played.Code, started)
}

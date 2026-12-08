// SPDX-License-Identifier: MIT

// Package alert gives the user an Alert when an Agent reaches an Event: a Sound, and a Desktop
// notification if they want one (SPEC-Alert-001).
package alert

import (
	"time"

	"github.com/astro05/AgentBell/internal/alert/sound"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
)

// A Sound and what plays one. The sound package declares them, next to the players it implements.
type (
	Sound  = sound.Sound
	Player = sound.Player
)

// Deps is what cmd/agentbell hands an Alerter: the parts that differ per machine.
type Deps struct {
	Mappers []EventMapper              // the Integrations, in registration order
	Players func(env cli.Env) []Player // usable players, in order (alert/sound.Select)
}

// Alerter holds Alert's commands.
type Alerter struct {
	deps Deps

	// Seams for tests; New sets the real ones.
	start    func(argv, environ []string) error // starts the background alert process
	bell     func() bool                        // rings the terminal bell; false without a terminal
	deadline time.Duration                      // how long the background alert process may run
}

// New returns an Alerter that uses d.
func New(d Deps) *Alerter {
	return &Alerter{deps: d, start: platform.StartDetached, bell: ringBell, deadline: alertDeadline}
}

// Commands returns the commands Alert adds to the command line.
func (a *Alerter) Commands() []cli.Command {
	return []cli.Command{a.notifyCommand(), a.testCommand(), a.alertCommand()}
}

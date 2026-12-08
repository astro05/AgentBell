// SPDX-License-Identifier: MIT

// Package alert gives the user an Alert when an Agent reaches an Event: a Sound, and a Desktop
// notification if they want one (SPEC-Alert-001).
package alert

import (
	"github.com/astro05/AgentBell/internal/alert/sound"
	"github.com/astro05/AgentBell/internal/cli"
)

// A Sound and what plays one. The sound package declares them, next to the players it implements.
type (
	Sound  = sound.Sound
	Player = sound.Player
)

// Deps is what cmd/agentbell hands an Alerter: the parts that differ per machine.
type Deps struct {
	Players func(env cli.Env) []Player // usable players, in order (alert/sound.Select)
}

// Alerter holds Alert's commands.
type Alerter struct{ deps Deps }

// New returns an Alerter that uses d.
func New(d Deps) *Alerter { return &Alerter{deps: d} }

// Commands returns the commands Alert adds to the command line.
func (a *Alerter) Commands() []cli.Command {
	return []cli.Command{a.testCommand()}
}

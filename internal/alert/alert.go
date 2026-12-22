// SPDX-License-Identifier: MIT

// Package alert gives the user an Alert when an Agent reaches an Event: a Sound, and a Desktop
// notification if they want one (SPEC-Alert-001).
package alert

import (
	"context"
	"runtime"
	"time"

	"github.com/astro05/AgentBell/internal/alert/desktop"
	"github.com/astro05/AgentBell/internal/alert/sound"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
)

// A Sound and what plays one, a Desktop notification and what shows one. The sound and desktop
// packages declare them, next to the players and notifiers they implement.
type (
	Sound        = sound.Sound
	Player       = sound.Player
	Notification = desktop.Notification
	Notifier     = desktop.Notifier
)

// Deps is what cmd/agentbell hands an Alerter: the parts that differ per machine.
type Deps struct {
	Mappers   []EventMapper                // the Integrations, in registration order
	Players   func(env cli.Env) []Player   // usable players, in order (alert/sound.Select)
	Notifiers func(env cli.Env) []Notifier // usable notifiers, in order (alert/desktop.Select); nil: none
	Host      func(env cli.Env) Host       // what the doctor section reads of the machine; nil: this OS, not WSL
	Getwd     func() (string, error)       // the folder this process runs in; nil: os.Getwd (Origin)
	// Phone sends a Phone alert and reports "phone-sent", or "phone-failed" and a code (D27);
	// nil: no Alert has a Phone alert. It must return by ctx's end and never panic.
	Phone func(ctx context.Context, env cli.Env, p PhoneAlert) (outcome, code string)
}

// PhoneAlert is what Deps.Phone gets of an Alert: the Event, the Agent's display name and the
// project's name ("" when there is none). Nothing else of the Request leaves the machine.
type PhoneAlert struct {
	Event   Event
	Agent   string
	Project string
}

// Alerter holds Alert's commands.
type Alerter struct {
	deps Deps

	// Seams for tests; New sets the real ones.
	start    func(argv, environ []string) error // starts the background alert process
	bell     func() bool                        // rings the terminal bell; false without a terminal
	deadline time.Duration                      // how long the background alert process may run
	// ancestors reads the process table for the Focus target (D21).
	ancestors func(pid, max int) ([]platform.Proc, error)
}

// New returns an Alerter that uses d.
func New(d Deps) *Alerter {
	if d.Notifiers == nil {
		d.Notifiers = func(cli.Env) []Notifier { return nil }
	}
	if d.Host == nil {
		d.Host = func(cli.Env) Host { return Host{GOOS: runtime.GOOS} }
	}
	return &Alerter{deps: d, start: platform.StartDetached, bell: ringBell, deadline: alertDeadline, ancestors: platform.Ancestors}
}

// RemoveAppRegistration deletes the Windows app ID that Desktop notifications registered for
// this user. It does nothing on other OSes, or when the app ID isn't there. Setup's purge calls
// it (SPEC-Alert-001 §3.4).
func RemoveAppRegistration() error { return desktop.RemoveAppRegistration() }

// Commands returns the commands Alert adds to the command line.
func (a *Alerter) Commands() []cli.Command {
	return []cli.Command{a.notifyCommand(), a.testCommand(), a.muteCommand(), a.unmuteCommand(), a.alertCommand()}
}

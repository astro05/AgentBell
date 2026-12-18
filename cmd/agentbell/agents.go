// SPDX-License-Identifier: MIT

//go:build !e2efake

package main

import (
	"context"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/integrations"
	"github.com/astro05/AgentBell/internal/setup"
)

// agents returns the Agents this program knows.
func agents() []setup.Integration { return integrations.All() }

// dispatcher is how the Wrapper gives its Alert: the Alerter's Dispatch.
func dispatcher(a *alert.Alerter) func(context.Context, cli.Env, alert.Request) alert.Outcome {
	return a.Dispatch
}

// removeAppRegistration is what `uninstall --purge` undoes besides AgentBell's own files.
func removeAppRegistration() error { return alert.RemoveAppRegistration() }

// clock is the clock of the run: nil, the machine's (cli.Run uses time.Now).
func clock() func() time.Time { return nil }

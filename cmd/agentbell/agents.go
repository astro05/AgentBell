// SPDX-License-Identifier: MIT

//go:build !e2efake

package main

import (
	"context"
	"errors"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/integrations"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/tray"
	trayhost "github.com/astro05/AgentBell/internal/tray/host"
)

// agents returns the Agents this program knows.
func agents() []setup.Integration { return integrations.All() }

// dispatcher is how the Wrapper gives its Alert: the Alerter's Dispatch.
func dispatcher(a *alert.Alerter) func(context.Context, cli.Env, alert.Request) alert.Outcome {
	return a.Dispatch
}

// removeAppRegistration is what `uninstall --purge` undoes besides AgentBell's own files.
func removeAppRegistration() error { return alert.RemoveAppRegistration() }

// stopTray and removeAutostart are what `uninstall --purge` does first: no Tray runs on, and none
// starts at sign-in (SPEC-Setup-001 D26).
func stopTray(ctx context.Context, env cli.Env) error { return tray.Stop(ctx, env.Dirs) }

func removeAutostart(env cli.Env) error { return tray.RemoveAutostart(env) }

// turnOnTray is how the First setup turns the Tray on: tr's TurnOn, with no tray on the desktop
// told as setup.ErrNoTray (REQ-Setup-001 D3).
func turnOnTray(tr *tray.Tray) func(context.Context, cli.Env) error {
	return func(ctx context.Context, env cli.Env) error {
		if err := tr.TurnOn(ctx, env); errors.Is(err, trayhost.ErrUnavailable) {
			return setup.ErrNoTray
		} else {
			return err
		}
	}
}

// clock is the clock of the run: nil, the machine's (cli.Run uses time.Now).
func clock() func() time.Time { return nil }

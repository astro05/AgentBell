// SPDX-License-Identifier: MIT

package setup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/cli/ui"
	"github.com/astro05/AgentBell/internal/config"
)

// ErrNoTray is what Deps.TurnOnTray returns when there is no tray on this desktop to show the
// Tray in: setup then goes on without it (REQ-Setup-001 D3).
var ErrNoTray = errors.New("there is no system tray on this desktop")

// keyDesktopOn is the config key of Desktop notifications.
const keyDesktopOn = "desktopNotification.enabled"

// firstSetup turns on Desktop notifications and the Tray at the First setup: a setup that finds no
// config file (REQ-Setup-001 D1). It asks nothing: both are on by default (D2). Writing the config
// file means later setups leave both as the user has them. With --json it prints nothing. It fails
// only when the run is cancelled.
func (s *Setup) firstSetup(ctx context.Context, env cli.Env, asJSON bool) error {
	if _, err := os.Stat(env.Dirs.ConfigFile); !errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	out, st := env.Stdout, env.Style()
	if asJSON {
		out = io.Discard
	}

	if err := config.Set(env.Dirs.ConfigFile, keyDesktopOn, "true"); err != nil {
		fmt.Fprintf(env.Stderr, "agentbell: warning: desktop notifications can't be turned on: %v\n", err)
	} else {
		fmt.Fprintln(out, st.Mark(ui.MarkOK)+" Desktop notifications are on (to turn them off: agentbell config set "+keyDesktopOn+" false).")
	}

	if s.deps.TurnOnTray == nil {
		return nil
	}
	switch err := s.deps.TurnOnTray(ctx, env); {
	case errors.Is(err, ErrNoTray):
		fmt.Fprintln(out, st.Mark(ui.MarkInfo)+" There is no system tray on this desktop, so the AgentBell tray is off.")
	case errors.Is(err, context.Canceled):
		return err
	case err != nil:
		fmt.Fprintf(env.Stderr, "agentbell: warning: the AgentBell tray can't be turned on: %v\n", err)
	default:
		fmt.Fprintln(out, st.Mark(ui.MarkOK)+" The AgentBell tray is running, and starts when you sign in (to stop that: agentbell tray --autostart off).")
	}
	return nil
}

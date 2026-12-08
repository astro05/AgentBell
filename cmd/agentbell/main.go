// SPDX-License-Identifier: MIT

// Command agentbell gives an Alert when an AI coding Agent finishes its turn, needs the user,
// or stops on an error.
package main

import (
	"context"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/alert/sound"
	"github.com/astro05/AgentBell/internal/cli"
)

// Set by release builds with -ldflags -X (SPEC-Distribution-001 D3); empty in development builds.
var version, commit, date string

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	alerter := alert.New(alert.Deps{Players: players})
	code := cli.Run(ctx, alerter.Commands(), os.Args[1:], cli.Env{
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Getenv: os.Getenv,
		Build:  cli.BuildInfo{Version: version, Commit: commit, Date: date},
	})
	stop()
	os.Exit(code)
}

// players returns the players that can play a Sound on this machine right now.
func players(env cli.Env) []alert.Player {
	const wsl = false // WSL gets its own players with SPEC-Alert-001 AC-35
	return sound.Select(runtime.GOOS, wsl, env.Getenv, exec.LookPath, os.Stat, filepath.Glob)
}

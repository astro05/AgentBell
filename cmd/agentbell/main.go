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
	"syscall"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/alert/desktop"
	"github.com/astro05/AgentBell/internal/alert/sound"
	"github.com/astro05/AgentBell/internal/cli"
)

// Set by release builds with -ldflags -X (SPEC-Distribution-001 D3); empty in development builds.
var version, commit, date string

func main() {
	// A request to end (Ctrl+C, a closed terminal, a logout) ends the context and not the process:
	// the command stops what it started, a player for one, and then exits (SPEC-Alert-001 INV-03).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	// A reader that goes away early (`agentbell config list | head -1`) is not an error: without
	// this, the first write to the closed pipe would end the process with SIGPIPE (SPEC-001 EC-17).
	// The signal is taken and dropped, not ignored: an ignored signal stays ignored in every
	// program AgentBell starts, and a player or a wrapped command must keep its own behaviour.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	alerter := alert.New(alert.Deps{Players: players, Notifiers: notifiers})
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

// notifiers returns the notifiers that can show a Desktop notification on this machine right now.
func notifiers(env cli.Env) []alert.Notifier {
	const wsl = false // as for the players
	return desktop.Select(runtime.GOOS, wsl, env.Dirs.State, env.Getenv, exec.LookPath, os.Stat)
}

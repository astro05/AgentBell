// SPDX-License-Identifier: MIT

// Command agentbell gives an Alert when an AI coding Agent finishes its turn, needs the user,
// or stops on an error.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/astro05/AgentBell/internal/cli"
)

// Set by release builds with -ldflags -X (SPEC-Distribution-001 D3); empty in development builds.
var version, commit, date string

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Run(ctx, nil, os.Args[1:], cli.Env{
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Getenv: os.Getenv,
		Build:  cli.BuildInfo{Version: version, Commit: commit, Date: date},
	})
	stop()
	os.Exit(code)
}

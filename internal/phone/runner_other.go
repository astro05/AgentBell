// SPDX-License-Identifier: MIT

//go:build !windows

package phone

import (
	"context"
	"os"
	"os/exec"
	"strings"

	"github.com/astro05/AgentBell/internal/platform"
)

// osRunner is this machine's.
func osRunner() runner {
	exe, err := os.Executable()
	if err != nil {
		exe = "agentbell"
	}
	return runner{
		run: func(ctx context.Context, argv []string, stdin string, environ []string) (string, int, error) {
			var out strings.Builder
			opts := platform.RunOptions{Stdout: &out}
			if stdin != "" {
				opts.Stdin = strings.NewReader(stdin)
			}
			if len(environ) > 0 {
				opts.Env = append(os.Environ(), environ...)
			}
			// A dialog waits for a person, so its ctx has no end; a clipboard program's has.
			exit, err := platform.RunBounded(ctx, argv, opts)
			return out.String(), exit, err
		},
		lookPath: exec.LookPath,
		start:    func(argv []string) error { return platform.StartDetached(argv, nil) },
		exe:      exe,
	}
}

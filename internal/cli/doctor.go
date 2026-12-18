// SPDX-License-Identifier: MIT

package cli

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/astro05/AgentBell/internal/doctor"

	"golang.org/x/term"
)

// Doctor returns the `doctor` command. modules make the sections of the feature modules, in the
// order given, from the Env of the run; they come between the built-in sections AgentBell and
// Configuration, and Log, which is last (§3.2). The command always exits 0 when it could run
// (D7): the problems are in the report.
func Doctor(modules ...func(env Env) doctor.Section) Command {
	var asJSON, pause bool
	return Command{
		Name:    "doctor",
		Group:   GroupUpkeep,
		Summary: "Explain the whole setup and point out what is wrong",
		Usage: `Usage: agentbell doctor [--json] [--pause]

Checks AgentBell's setup on this machine and explains it, section by section:
this program, the configuration, Alerts (players and notifiers), the agents and
their hooks, and the log. Each problem comes with what to do about it. It
changes nothing, and exits 0 also when it finds problems.

Flags:
  --json    print one JSON document instead of text
  --pause   after the report, wait for Enter (the tray's Run doctor window)
`,
		Flags: func(fs *flag.FlagSet) {
			fs.BoolVar(&asJSON, "json", false, "")
			fs.BoolVar(&pause, "pause", false, "")
		},
		Run: func(ctx context.Context, env Env, args []string) error {
			if len(args) > 0 {
				return ExtraArgument(args[0])
			}
			if asJSON && pause {
				return UsageError("--pause goes with the text report, not --json")
			}
			executable, err := os.Executable()
			if err != nil {
				executable = ""
			}
			sections := []doctor.Section{
				doctor.AgentBell(
					fmt.Sprintf("%s (%s, %s)", orDefault(env.Build.Version, "dev"), orDefault(env.Build.Commit, "unknown"), orDefault(env.Build.Date, "unknown")),
					executable, runtime.GOOS+"/"+runtime.GOARCH),
				doctor.Configuration(env.Dirs.ConfigFile, env.Config.Settings(), env.ConfigProblems),
			}
			for _, section := range modules {
				sections = append(sections, section(env))
			}
			sections = append(sections, doctor.Log(env.Log))
			doctor.Run(ctx, sections, env.Stdout, asJSON, env.Style())
			if err := ctx.Err(); err != nil {
				return err // Ctrl+C ends the report: exit 130
			}
			if pause && stdinIsTerminal(env.Stdin) {
				// D19: the window the Tray opened stays until the user has read it.
				_, _ = fmt.Fprintln(env.Stdout, env.Style().Dim("Press Enter to close."))
				_, _ = bufio.NewReader(env.Stdin).ReadString('\n')
			}
			return nil
		},
	}
}

// stdinIsTerminal reports whether stdin is a terminal a person types into.
func stdinIsTerminal(stdin io.Reader) bool {
	f, ok := stdin.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

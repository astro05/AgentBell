// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime"

	"github.com/astro05/AgentBell/internal/doctor"
)

// Doctor returns the `doctor` command. modules make the sections of the feature modules, in the
// order given, from the Env of the run; they come between the built-in sections AgentBell and
// Configuration, and Log, which is last (§3.2). The command always exits 0 when it could run
// (D7): the problems are in the report.
func Doctor(modules ...func(env Env) doctor.Section) Command {
	var asJSON bool
	return Command{
		Name:    "doctor",
		Group:   GroupUpkeep,
		Summary: "Explain the whole setup and point out what is wrong",
		Usage: `Usage: agentbell doctor [--json]

Checks AgentBell's setup on this machine and explains it, section by section:
this program, the configuration, Alerts (players and notifiers), the agents and
their hooks, and the log. Each problem comes with what to do about it. It
changes nothing, and exits 0 also when it finds problems.

Flags:
  --json   print one JSON document instead of text
`,
		Flags: func(fs *flag.FlagSet) { fs.BoolVar(&asJSON, "json", false, "") },
		Run: func(ctx context.Context, env Env, args []string) error {
			if len(args) > 0 {
				return ExtraArgument(args[0])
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
			return ctx.Err() // Ctrl+C ends the report: exit 130
		},
	}
}

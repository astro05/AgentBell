// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"runtime"
)

func versionCommand() Command {
	var asJSON bool
	return Command{
		Name:    "version",
		Group:   GroupUpkeep,
		Summary: "Print AgentBell's version",
		Usage: `Usage: agentbell version [--json]

Prints the version, commit and build date of this agentbell program, and the
OS and architecture it was built for. 'agentbell --version' is the same.

Flags:
  --json   print one JSON document instead of text
`,
		Flags: func(fs *flag.FlagSet) { fs.BoolVar(&asJSON, "json", false, "") },
		Run: func(_ context.Context, env Env, args []string) error {
			if len(args) > 0 {
				return ExtraArgument(args[0])
			}
			v := versionInfo{
				SchemaVersion: 1,
				Version:       orDefault(env.Build.Version, "dev"),
				Commit:        orDefault(env.Build.Commit, "unknown"),
				Date:          orDefault(env.Build.Date, "unknown"),
				OS:            runtime.GOOS,
				Arch:          runtime.GOARCH,
			}
			// A failed write means stdout was closed (`| head -1`): not an error (EC-17).
			if asJSON {
				_ = json.NewEncoder(env.Stdout).Encode(v)
				return nil
			}
			fmt.Fprintf(env.Stdout, "agentbell %s (%s, %s, %s/%s)\n", v.Version, v.Commit, v.Date, v.OS, v.Arch)
			return nil
		},
	}
}

// versionInfo is the `version --json` document; the field order is the contract (SPEC-001 §3.2).
type versionInfo struct {
	SchemaVersion int    `json:"schemaVersion"`
	Version       string `json:"version"`
	Commit        string `json:"commit"`
	Date          string `json:"date"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

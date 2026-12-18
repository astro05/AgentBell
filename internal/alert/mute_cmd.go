// SPDX-License-Identifier: MIT

package alert

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"time"

	"github.com/astro05/AgentBell/internal/alert/desktop"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/cli/ui"
)

// The codes of mute and unmute (SPEC-Alert-001 §4.2).
const codeNoProject = "E_NO_PROJECT"

// muteReport is the `mute --json` document; the field order is the contract (§3.2).
type muteReport struct {
	SchemaVersion int    `json:"schemaVersion"`
	Project       string `json:"project"`
	Place         string `json:"place"`
	Until         string `json:"until"`
}

// unmuteReport is the `unmute --json` document.
type unmuteReport struct {
	SchemaVersion int    `json:"schemaVersion"`
	Project       string `json:"project"`
}

func (a *Alerter) muteCommand() cli.Command {
	var project string
	var asJSON bool
	return cli.Command{
		Name:    "mute",
		Group:   cli.GroupAlerts,
		Summary: "Silence Alerts for a while, of every project or of one",
		Usage: `Usage: agentbell mute 30m|1h|tomorrow [--project <folder>] [--json]

Silences the Sound and the Desktop notification of every Alert until the time
given: in 30 minutes, in an hour, or tomorrow at 08:00. The Mute holds whether
the Tray runs or not, and ends by itself. 'agentbell unmute' ends it sooner.

Flags:
  --project <folder>   mute only the project in this folder ("." is this one)
  --json               print one JSON document instead of text
`,
		Flags: func(fs *flag.FlagSet) {
			fs.StringVar(&project, "project", "", "")
			fs.BoolVar(&asJSON, "json", false, "")
		},
		Run: func(_ context.Context, env cli.Env, args []string) error {
			if len(args) == 0 {
				return cli.UsageError("say how long: 30m, 1h or tomorrow")
			}
			if len(args) > 1 {
				return cli.ExtraArgument(args[1])
			}
			d, ok := ParseMuteFor(args[0])
			if !ok {
				return cli.UsageError(fmt.Sprintf("%q is not a duration of a Mute: use 30m, 1h or tomorrow", args[0]))
			}
			name, place, err := a.muteProject(project)
			if err != nil {
				return err
			}
			now := env.Now()
			until := MuteEnd(d, now)
			if err := setMute(env.Dirs, place, name, until, now); err != nil {
				return muteWriteError(err)
			}
			if asJSON {
				return json.NewEncoder(env.Stdout).Encode(muteReport{SchemaVersion: 1, Project: name, Place: place, Until: until.Format(time.RFC3339)})
			}
			what := "Alerts"
			if name != "" {
				what = "Alerts of " + name
			}
			_, _ = fmt.Fprintf(env.Stdout, "%s %s muted until %s.\n", env.Style().Mark(ui.MarkOK), what, ClockTime(until, now))
			return nil
		},
	}
}

func (a *Alerter) unmuteCommand() cli.Command {
	var project string
	var asJSON bool
	return cli.Command{
		Name:    "unmute",
		Group:   cli.GroupAlerts,
		Summary: "End a Mute now",
		Usage: `Usage: agentbell unmute [--project <folder>] [--json]

Ends every Mute, so that Alerts sound again.

Flags:
  --project <folder>   end only the Mute of the project in this folder
  --json               print one JSON document instead of text
`,
		Flags: func(fs *flag.FlagSet) {
			fs.StringVar(&project, "project", "", "")
			fs.BoolVar(&asJSON, "json", false, "")
		},
		Run: func(_ context.Context, env cli.Env, args []string) error {
			if len(args) > 0 {
				return cli.ExtraArgument(args[0])
			}
			name, place, err := a.muteProject(project)
			if err != nil {
				return err
			}
			if err := clearMute(env.Dirs, place, env.Now()); err != nil {
				return muteWriteError(err)
			}
			if asJSON {
				return json.NewEncoder(env.Stdout).Encode(unmuteReport{SchemaVersion: 1, Project: name})
			}
			what := "Alerts"
			if name != "" {
				what = "Alerts of " + name
			}
			_, _ = fmt.Fprintf(env.Stdout, "%s %s unmuted.\n", env.Style().Mark(ui.MarkOK), what)
			return nil
		},
	}
}

// muteProject is the project and place of --project; both "" without the flag. A folder that
// gives no project (a root) is E_NO_PROJECT.
func (a *Alerter) muteProject(folder string) (project, place string, err error) {
	if folder == "" {
		return "", "", nil
	}
	abs := folder
	if !filepath.IsAbs(abs) {
		wd, err := a.getwd()
		if err != nil {
			return "", "", &cli.Error{Code: codeNoProject, Exit: 2, Message: folder + " is not a project folder"}
		}
		abs = filepath.Join(wd, folder)
	}
	project, place = desktop.Project(abs), desktop.Place(abs)
	if place == "" {
		return "", "", &cli.Error{Code: codeNoProject, Exit: 2, Message: folder + " is not a project folder"}
	}
	return project, place, nil
}

// muteWriteError is E_MUTE_WRITE with the OS's reason.
func muteWriteError(err error) error {
	var m *MuteError
	if errors.As(err, &m) {
		err = m.Err
	}
	return &cli.Error{Code: CodeMuteWrite, Exit: 1, Message: "can't write the Mute: " + err.Error()}
}

// ClockTime is how a time later than now is shown: 14:30 on the same day, tomorrow 08:00 on the
// next, else the date too (EC-49).
func ClockTime(t, now time.Time) string {
	t = t.In(now.Location())
	y, m, d := now.Date()
	ty, tm, td := t.Date()
	switch {
	case ty == y && tm == m && td == d:
		return t.Format("15:04")
	case t.Sub(time.Date(y, m, d+1, 0, 0, 0, 0, now.Location())) < 24*time.Hour && !t.Before(time.Date(y, m, d+1, 0, 0, 0, 0, now.Location())):
		return "tomorrow " + t.Format("15:04")
	}
	return t.Format("2 Jan 15:04")
}

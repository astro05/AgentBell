// SPDX-License-Identifier: MIT

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/astro05/AgentBell/internal/cli/ui"
	"github.com/astro05/AgentBell/internal/config"
)

// The subcommands of `agentbell config` (SPEC-001 §3.2).
const (
	configPath  = "path"
	configList  = "list"
	configGet   = "get"
	configSet   = "set"
	configUnset = "unset"
)

// configCommand shows the settings and where they are kept.
func configCommand() Command {
	var asJSON bool
	var project string
	return Command{
		Name:    "config",
		Group:   GroupUpkeep,
		Summary: "Show or change AgentBell's settings",
		Usage: `Usage: agentbell config path
       agentbell config list [--json]
       agentbell config get <key>
       agentbell config set <key> <value>
       agentbell config unset <key>
       agentbell config get|set|unset project.sound [<value>] [--project <folder>]

  path    print where the config file is
  list    show every setting, its value, and whether it is the default or from the file
  get     print one setting's value, as JSON: true, 3, "chime"
  set     change one setting in the config file; the rest of the file stays as it is
  unset   take one setting out of the config file, so it has its default again

Keys:
  sound.enabled                  true or false: Alerts make a Sound
  sound.default                  the Sound: chime, bell, ping, blip, trill, knock, wood,
                                 or the full path of a .wav file
  sound.done, sound.waiting, sound.error
                                 the Sound of one Event, when it differs
  desktopNotification.enabled    true or false: Alerts show a Desktop notification
  events.done, events.waiting, events.error
                                 true or false: alert on this Event
  cooldownSeconds                0 to 60: Alerts of one Agent closer together merge into one
  tray.taskbarCounts             true or false: the tray shows the Agents' counts on the
                                 Windows taskbar
  phone.enabled                  true or false: Alerts also go to your phone
                                 ('agentbell phone on' turns it on and tests it)
  phone.events.done, phone.events.waiting, phone.events.error
                                 true or false: a Phone alert for this Event
  phone.showProject              true or false: a Phone alert names the project
  phone.server                   the ntfy server, when it isn't https://ntfy.sh
  phone.channel                  the Channel name; shown masked ('agentbell phone'
                                 shows it in full)
  update.check                   true or false: the tray looks for a newer release once
                                 a day and tells you
  agents.<agent-id>.muted        true or false: no Alerts for this Agent
  project.sound                  the Sound of every Alert from one project and the
                                 folders below it: a built-in Sound or a .wav file

Flags:
  --json               with list: print one JSON document instead of text
  --project <folder>   with project.sound: the project's folder ("." is this one,
                       and the default)
`,
		Flags: func(fs *flag.FlagSet) {
			fs.BoolVar(&asJSON, "json", false, "")
			fs.StringVar(&project, "project", "", "")
		},
		Run: func(_ context.Context, env Env, args []string) error {
			if len(args) == 0 {
				return UsageError("config needs to know what to do: path, list, get, set or unset")
			}
			sub, args := args[0], args[1:]
			want := map[string]int{configPath: 0, configList: 0, configGet: 1, configSet: 2, configUnset: 1}
			n, ok := want[sub]
			switch {
			case !ok:
				return UsageError(fmt.Sprintf("unknown config command %q", sub) +
					didYouMean(sub, []string{configPath, configList, configGet, configSet, configUnset}))
			case len(args) > n:
				return ExtraArgument(args[n])
			case len(args) < n && len(args) == 0:
				return UsageError("config " + sub + " needs a key")
			case len(args) < n:
				return UsageError("config set needs a value for " + args[0])
			case asJSON && sub != configList && sub != configGet:
				// --json promises one JSON document on stdout (INV-02), and these print none.
				return UsageError("--json goes with config list and config get")
			}
			if len(args) > 0 && args[0] == config.ProjectSoundKey {
				return projectSound(env, sub, project, args[1:])
			}
			if project != "" {
				return UsageError("--project goes with " + config.ProjectSoundKey + " only")
			}
			switch sub {
			case configPath:
				if env.Dirs.ConfigFile == "" {
					return configError(config.ErrNoFile)
				}
				fmt.Fprintln(env.Stdout, env.Dirs.ConfigFile)
				return nil
			case configList:
				listSettings(env, asJSON)
				return nil
			case configSet:
				return configError(config.Set(env.Dirs.ConfigFile, args[0], args[1]))
			case configUnset:
				return configError(config.Unset(env.Dirs.ConfigFile, args[0]))
			}
			value, err := config.Get(env.Config, args[0])
			if err != nil {
				return configError(err)
			}
			writeJSON(env.Stdout, value)
			return nil
		},
	}
}

// settingsList is the `config list --json` document; the field order is the contract (§3.2).
type settingsList struct {
	SchemaVersion int             `json:"schemaVersion"`
	File          string          `json:"file"`
	Settings      []listedSetting `json:"settings"`
	Problems      []listedProblem `json:"problems"`
}

type listedSetting struct {
	Key     string `json:"key"`
	Value   any    `json:"value"`
	Source  string `json:"source"`
	Project string `json:"project,omitempty"` // a Project Sound's folder (0.15.0)
}

type listedProblem struct {
	Key     string `json:"key"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// listSettings prints every setting with its effective value and source, as a table (D14), then
// one line for each thing wrong with the config file. A failed write means stdout was closed
// (`| head -1`): not an error (EC-17).
func listSettings(env Env, asJSON bool) {
	settings := env.Config.Settings()
	if asJSON {
		doc := settingsList{SchemaVersion: 1, File: env.Dirs.ConfigFile, Settings: []listedSetting{}, Problems: []listedProblem{}}
		for _, s := range settings {
			doc.Settings = append(doc.Settings, listedSetting(s))
		}
		for _, p := range env.ConfigProblems {
			doc.Problems = append(doc.Problems, listedProblem(p))
		}
		writeJSON(env.Stdout, doc)
		return
	}
	st := env.Style()
	table := ui.Table{Head: []string{"Setting", "Value", "From"}}
	for _, s := range settings {
		from := st.Dim("default")
		if s.Source == config.SourceFile {
			from = st.Bold("config file")
		}
		key := s.Key
		if s.Project != "" {
			key += " · " + s.Project
		}
		table.Rows = append(table.Rows, []string{printable(key), printable(fmt.Sprint(s.Value)), from})
	}
	var b strings.Builder
	_ = st.WriteTable(&b, table)
	for _, p := range env.ConfigProblems {
		// A problem of the whole file (it can't be read) names the file where a key would be.
		about := p.Key
		if about == "" {
			about = env.Dirs.ConfigFile
		}
		fmt.Fprintf(&b, "%s %s  %s (%s)\n", st.Mark(ui.MarkProblem), printable(about), p.Message, p.Code)
	}
	_, _ = io.WriteString(env.Stdout, b.String())
}

// printable is s as it may be shown on a terminal: a key or a value comes from the user's file,
// and a control character in it (an escape sequence, a line break) must not reach the screen.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return unicode.ReplacementChar
		}
		return r
	}, s)
}

// writeJSON prints v as one line of JSON. Paths keep their own characters: nothing is HTML here.
func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v) // a failed write means the stream was closed (EC-17)
}

// configError turns an error of the config package into what the shell shows, with the exit code
// of its kind (SPEC-001 §4.2).
func configError(err error) error {
	var e *config.Error
	if !errors.As(err, &e) {
		return err // nil, or a mistake of AgentBell's own
	}
	shown := &Error{Code: e.Code, Exit: exitFailure, Message: e.Message}
	switch e.Code {
	case config.CodeKey:
		shown.Exit = exitUsage
		shown.hint = "The keys are: " + strings.Join(config.Keys(), ", ")
	case config.CodeValue:
		shown.Exit = exitUsage
	}
	return shown
}

// projectSound runs `config get|set|unset project.sound` for the folder of --project: made
// absolute against the current folder, which is also the default (SPEC-001 D17).
func projectSound(env Env, sub, folder string, rest []string) error {
	if sub != configGet && sub != configSet && sub != configUnset {
		return UsageError("--project goes with config get, set and unset")
	}
	if folder == "" {
		folder = "."
	}
	abs, err := filepath.Abs(folder)
	if err != nil {
		return configError(&config.Error{Code: config.CodeValue, Message: fmt.Sprintf("%s: %s can't be made a full path", config.ProjectSoundKey, folder)})
	}
	switch sub {
	case configSet:
		return configError(config.SetProject(env.Dirs.ConfigFile, abs, rest[0]))
	case configUnset:
		return configError(config.UnsetProject(env.Dirs.ConfigFile, abs))
	}
	if ref, ok := env.Config.ProjectSound(abs); ok {
		writeJSON(env.Stdout, string(ref))
	} else {
		writeJSON(env.Stdout, nil)
	}
	return nil
}

// SPDX-License-Identifier: MIT

package doctor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/astro05/AgentBell/internal/applog"
	"github.com/astro05/AgentBell/internal/config"
)

// AgentBell is the first section: this program's version, where it is, and what it was built for.
// version is as `agentbell version` prints it; executable is "" when the OS doesn't say.
func AgentBell(version, executable, platform string) Section {
	return Func("AgentBell", func(context.Context) []Item {
		program := Item{Label: "Program", Value: executable, Status: StatusOK}
		if executable == "" {
			program = Item{Label: "Program", Value: "unknown", Status: StatusWarn, Hint: "the OS doesn't say where this program is"}
		}
		return []Item{
			{Label: "Version", Value: version, Status: StatusOK},
			program,
			{Label: "Platform", Value: platform, Status: StatusInfo},
		}
	})
}

// Configuration is the section of the config file: where it is, whether it exists, the effective
// settings, and what is wrong with it. A file newer than this release is a warning: its keys
// that this release knows still apply (SPEC-001 Q10).
func Configuration(file string, settings []config.Setting, problems []config.Problem) Section {
	return Func("Configuration", func(context.Context) []Item {
		if file == "" {
			// EC-21: no folder for it; the defaults apply.
			return append([]Item{{Label: "File", Value: "none: no configuration folder is known", Status: StatusWarn,
				Hint: "set HOME (or APPDATA on Windows), or AGENTBELL_CONFIG"}}, settingItems(settings)...)
		}
		items := []Item{{Label: "File", Value: file, Status: StatusOK}}
		switch _, err := os.Stat(file); {
		case err == nil:
			items = append(items, Item{Label: "Exists", Value: "yes", Status: StatusOK})
		case errors.Is(err, fs.ErrNotExist):
			items = append(items, Item{Label: "Exists", Value: "no: the defaults apply", Status: StatusInfo,
				Hint: "agentbell config set <key> <value> makes it"})
		default:
			items = append(items, Item{Label: "Exists", Value: "can't tell: " + err.Error(), Status: StatusWarn})
		}
		items = append(items, settingItems(settings)...)
		for _, p := range problems {
			label := p.Key
			if label == "" {
				label = "File"
			}
			it := Item{Label: label, Value: p.Message + " (" + p.Code + ")", Status: StatusProblem,
				Hint: "fix it in the file, or with agentbell config set / unset; the default applies until then"}
			if p.Code == config.CodeNewer {
				it.Status, it.Hint = StatusWarn, "update AgentBell: agentbell update"
			}
			items = append(items, it)
		}
		return items
	})
}

// settingItems lists the effective settings, each with where its value comes from.
func settingItems(settings []config.Setting) []Item {
	items := make([]Item, 0, len(settings))
	for _, s := range settings {
		items = append(items, Item{Label: s.Key, Value: fmt.Sprintf("%v (%s)", s.Value, s.Source), Status: StatusInfo})
	}
	return items
}

// The number of the log's lines the Log section shows.
const logLines = 20

// Log is the last section: the log file, its size and last lines, and why it can't be written.
func Log(l *applog.Logger) Section {
	return Func("Log", func(context.Context) []Item {
		items := []Item{{Label: "File", Value: l.Path(), Status: StatusOK}}
		if problem := l.Problem(); problem != "" {
			items[0].Status = StatusProblem
			items = append(items, Item{Label: "Writing", Value: problem, Status: StatusProblem,
				Hint: "AgentBell works without its log; make the state folder writable to keep one"})
		}
		content, err := os.ReadFile(l.Path())
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return append(items, Item{Label: "Size", Value: "no log yet", Status: StatusInfo})
		case err != nil:
			return append(items, Item{Label: "Size", Value: "can't be read: " + err.Error(), Status: StatusWarn})
		}
		items = append(items, Item{Label: "Size", Value: fmt.Sprintf("%d bytes", len(content)), Status: StatusInfo})
		if last := lastLines(content, logLines); last != "" {
			items = append(items, Item{Label: fmt.Sprintf("Last %d lines", logLines), Value: last, Status: StatusInfo})
		}
		return items
	})
}

// lastLines returns the last n lines of content.
func lastLines(content []byte, n int) string {
	lines := strings.Split(strings.TrimRight(string(bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

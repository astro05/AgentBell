// SPDX-License-Identifier: MIT

package alert

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/astro05/AgentBell/internal/platform"
)

// Mute is what mute.json holds (SPEC-Alert-001 D23): a Mute of everything, and Mutes of one
// project each.
type Mute struct {
	Until    time.Time     // the Mute of everything; zero when none
	Projects []ProjectMute // one per place
}

// ProjectMute is the Mute of one project, by its place.
type ProjectMute struct {
	Place   string // 8 hex
	Project string // the project's name, for display
	Until   time.Time
}

// MuteFor is how long a Mute holds: the three durations there are (plan Q-12).
type MuteFor string

// The durations of a Mute.
const (
	Mute30m      MuteFor = "30m"
	Mute1h       MuteFor = "1h"
	MuteTomorrow MuteFor = "tomorrow"
)

// ParseMuteFor returns the duration named s.
func ParseMuteFor(s string) (MuteFor, bool) {
	switch d := MuteFor(s); d {
	case Mute30m, Mute1h, MuteTomorrow:
		return d, true
	}
	return "", false
}

// MuteEnd is when a Mute of d started at now ends: now+30 min, now+1 h, or the next calendar day
// at 08:00 in now's location.
func MuteEnd(d MuteFor, now time.Time) time.Time {
	switch d {
	case Mute30m:
		return now.Add(30 * time.Minute)
	case Mute1h:
		return now.Add(time.Hour)
	}
	y, m, day := now.Date()
	return time.Date(y, m, day+1, 8, 0, 0, 0, now.Location())
}

// Muted reports whether a Mute holds at now for an Alert from place: one of everything, or of
// that place.
func (m Mute) Muted(place string, now time.Time) bool {
	if now.Before(m.Until) {
		return true
	}
	for _, p := range m.Projects {
		if place != "" && p.Place == place && now.Before(p.Until) {
			return true
		}
	}
	return false
}

// The file of a Mute, and its error code.
const (
	muteFile      = "mute.json"
	muteVersion   = 1
	CodeMuteWrite = "E_MUTE_WRITE"
)

type muteJSON struct {
	SchemaVersion int               `json:"schemaVersion"`
	Until         string            `json:"until"`
	Projects      []projectMuteJSON `json:"projects"`
}

type projectMuteJSON struct {
	Place   string `json:"place"`
	Project string `json:"project"`
	Until   string `json:"until"`
}

// ReadMute reads mute.json, leaving out entries that have ended at now. A missing or unreadable
// file, or one of another schemaVersion, is no Mute (fail open).
func ReadMute(dirs platform.Dirs, now time.Time) Mute {
	if dirs.State == "" {
		return Mute{}
	}
	b, err := os.ReadFile(filepath.Join(dirs.State, muteFile))
	if err != nil {
		return Mute{}
	}
	var f muteJSON
	if json.Unmarshal(b, &f) != nil || f.SchemaVersion != muteVersion {
		return Mute{}
	}
	var m Mute
	if until := parseTime(f.Until); now.Before(until) {
		m.Until = until
	}
	for _, p := range f.Projects {
		until := parseTime(p.Until)
		if now.Before(until) && isPlace(p.Place) {
			m.Projects = append(m.Projects, ProjectMute{Place: p.Place, Project: p.Project, Until: until})
		}
	}
	return m
}

// SetMute mutes everything (place "") or one place until the time given, replacing that entry.
// Entries that have ended are dropped. E_MUTE_WRITE when the file can't be written.
func SetMute(dirs platform.Dirs, place, project string, until time.Time) error {
	return setMute(dirs, place, project, until, time.Now())
}

// ClearMute ends the Mute of one place, or with place "" every Mute. E_MUTE_WRITE.
func ClearMute(dirs platform.Dirs, place string) error {
	return clearMute(dirs, place, time.Now())
}

func setMute(dirs platform.Dirs, place, project string, until, now time.Time) error {
	m := ReadMute(dirs, now)
	if place == "" {
		m.Until = until
	} else {
		m.Projects = append(without(m.Projects, place), ProjectMute{Place: place, Project: project, Until: until})
	}
	return writeMute(dirs, m)
}

func clearMute(dirs platform.Dirs, place string, now time.Time) error {
	m := Mute{}
	if place != "" {
		m = ReadMute(dirs, now)
		m.Projects = without(m.Projects, place)
	}
	return writeMute(dirs, m)
}

// without is ps less the Mute of place.
func without(ps []ProjectMute, place string) []ProjectMute {
	var kept []ProjectMute
	for _, p := range ps {
		if p.Place != place {
			kept = append(kept, p)
		}
	}
	return kept
}

// MuteError is a Mute that couldn't be written.
type MuteError struct{ Err error }

func (e *MuteError) Error() string { return e.Err.Error() }
func (e *MuteError) Unwrap() error { return e.Err }

func writeMute(dirs platform.Dirs, m Mute) error {
	if dirs.State == "" {
		return &MuteError{Err: errors.New("there is no state folder")}
	}
	f := muteJSON{SchemaVersion: muteVersion, Until: formatTime(m.Until), Projects: []projectMuteJSON{}}
	for _, p := range m.Projects {
		f.Projects = append(f.Projects, projectMuteJSON{Place: p.Place, Project: p.Project, Until: formatTime(p.Until)})
	}
	b, _ := json.Marshal(f)
	if err := os.MkdirAll(dirs.State, 0o700); err != nil {
		return &MuteError{Err: err}
	}
	if err := writeWhole(filepath.Join(dirs.State, muteFile), b); err != nil {
		return &MuteError{Err: err}
	}
	return nil
}

// isPlace reports whether s is a place: 8 lower-case hex.
func isPlace(s string) bool {
	return len(s) == 8 && isKey(s+s)
}

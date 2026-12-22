// SPDX-License-Identifier: MIT

// Package config is AgentBell's settings file, config.json: its schema, its defaults, reading it
// without ever failing, and changing one key without disturbing the rest (SPEC-001 §3.1
// "Configuration").
package config

import (
	"path/filepath"
	"slices"
	"strings"
)

// Config is the effective configuration: file values over defaults.
type Config struct {
	Version             int // 1
	Sound               SoundSettings
	DesktopNotification struct{ Enabled bool }
	Events              struct{ Done, Waiting, Error bool }
	CooldownSeconds     int                          // 0..60
	Agents              map[string]AgentSettings     // key: Agent ID
	Projects            []ProjectSettings            // the Project Sounds, in file order, one per folder (0.15.0)
	Tray                struct{ TaskbarCounts bool } // the Tray's counts on the Windows taskbar (0.16.0)
	Phone               PhoneSettings                // Phone alerts (0.19.0)
	Update              struct{ Check bool }         // the Tray's daily look for a newer release (0.21.0)

	fromFile map[string]bool // the dotted keys whose value came from the file
}

// SoundSettings says whether Alerts make a Sound, and which one.
type SoundSettings struct {
	Enabled              bool
	Default              SoundRef
	Done, Waiting, Error *SoundRef // nil = use Default
}

// AgentSettings are the settings of one Agent.
type AgentSettings struct{ Muted bool }

// SoundRef is a built-in Sound's name (BuiltInSounds), or an absolute path to a file whose name
// ends in ".wav" (any case).
// Relative paths are invalid. Set checks that the file exists; whether it can be played is
// Alert's to find out.
type SoundRef string

// The built-in Sounds a SoundRef can name.
const (
	chime SoundRef = "chime"
	bell  SoundRef = "bell"
)

// builtInSounds are the names of the built-in Sounds, in the order menus and messages give them:
// the Event default Sounds first, then the short ones (0.17.0). The sound package makes a Sound of
// each; a test checks that the two lists agree.
var builtInSounds = []SoundRef{chime, bell, "ping", "blip", "trill", "knock", "wood"}

// BuiltInSounds returns the names of the built-in Sounds.
func BuiltInSounds() []SoundRef { return slices.Clone(builtInSounds) }

// BuiltIn says whether r names a built-in Sound.
func (r SoundRef) BuiltIn() bool { return slices.Contains(builtInSounds, r) }

// soundChoices is the built-in Sounds, for messages: "chime, bell, …, wood".
func soundChoices() string {
	names := make([]string, len(builtInSounds))
	for i, r := range builtInSounds {
		names[i] = string(r)
	}
	return strings.Join(names, ", ")
}

func (r SoundRef) valid() bool {
	if r.BuiltIn() {
		return true
	}
	return filepath.IsAbs(string(r)) && strings.EqualFold(filepath.Ext(string(r)), ".wav")
}

// Problem is a non-fatal issue found while loading.
type Problem struct {
	Key     string // dotted key, "" for the whole file
	Code    string // CodeParse, CodeKey, CodeValue or CodeNewer
	Message string // AgentBell's own words; never file content
}

// The codes of this package (SPEC-001 §4.2).
const (
	CodeParse = "E_CONFIG_PARSE" // the file can't be read as a JSON object
	CodeKey   = "E_CONFIG_KEY"   // a key that doesn't exist
	CodeValue = "E_CONFIG_VALUE" // a value its key can't take
	CodeNewer = "E_CONFIG_NEWER" // the file's version is higher than this release knows
	CodeWrite = "E_CONFIG_WRITE" // the file couldn't be written
)

// Error is a failure of Get, Set or Unset, with one of the codes above.
type Error struct {
	Code    string
	Message string // for the user, in AgentBell's own words
}

func (e *Error) Error() string { return e.Message + " (" + e.Code + ")" }

// version is the file schema this release reads and writes.
const version = 1

// The keys, as the file nests them and as `config get/set/unset` names them (dotted).
const (
	keyVersion      = "version"
	keySound        = "sound"
	keyDesktop      = "desktopNotification"
	keyEvents       = "events"
	keyCooldown     = "cooldownSeconds"
	keyAgents       = "agents"
	keyEnabled      = "enabled"
	keyDefault      = "default"
	keyDone         = "done"
	keyWaiting      = "waiting"
	keyError        = "error"
	keyMuted        = "muted"
	keyTray         = "tray"
	keyTaskbar      = "taskbarCounts"
	keyTrayCounts   = keyTray + "." + keyTaskbar
	keyUpdate       = "update"
	keyCheck        = "check"
	keyUpdateCheck  = keyUpdate + "." + keyCheck
	keySoundEnabled = keySound + "." + keyEnabled
	keySoundDefault = keySound + "." + keyDefault
	keySoundDone    = keySound + "." + keyDone
	keySoundWaiting = keySound + "." + keyWaiting
	keySoundError   = keySound + "." + keyError
	keyDesktopOn    = keyDesktop + "." + keyEnabled
	keyEventDone    = keyEvents + "." + keyDone
	keyEventWaiting = keyEvents + "." + keyWaiting
	keyEventError   = keyEvents + "." + keyError
	keyAgentPattern = keyAgents + ".<agent-id>." + keyMuted
)

// The limits of cooldownSeconds.
const (
	minCooldown = 0
	maxCooldown = 60
)

// isAgentID reports whether id has the form of an Agent ID: kebab-case,
// ^[a-z0-9]+(-[a-z0-9]+)*$.
func isAgentID(id string) bool {
	hyphen := true // a hyphen can't come first, last, or after another
	for _, c := range []byte(id) {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			hyphen = false
		case c == '-' && !hyphen:
			hyphen = true
		default:
			return false
		}
	}
	return !hyphen
}

// Keys lists the dotted keys, with "agents.<agent-id>.muted" as a pattern, for help and error
// messages.
func Keys() []string {
	keys := []string{
		keySoundEnabled, keySoundDefault, keySoundDone, keySoundWaiting, keySoundError,
		keyDesktopOn, keyEventDone, keyEventWaiting, keyEventError, keyCooldown, keyTrayCounts,
	}
	return append(append(keys, phoneKeys...), keyUpdateCheck, keyAgentPattern)
}

// defaults is the configuration of a machine with no config file.
func defaults() Config {
	c := Config{Version: version, CooldownSeconds: 3}
	c.Sound = SoundSettings{Enabled: true, Default: chime}
	c.Events.Done, c.Events.Waiting, c.Events.Error = true, true, true
	c.Tray.TaskbarCounts = true
	c.Phone = phoneDefaults()
	c.Update.Check = true
	return c
}

// agentKey is the dotted key of one Agent's "muted" setting.
func agentKey(id string) string { return keyAgents + "." + id + "." + keyMuted }

// agentOf returns the Agent ID inside a dotted key of the form agents.<agent-id>.muted.
func agentOf(key string) (id string, ok bool) {
	id, ok = strings.CutPrefix(key, keyAgents+".")
	if !ok {
		return "", false
	}
	return strings.CutSuffix(id, "."+keyMuted)
}

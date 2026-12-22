// SPDX-License-Identifier: MIT

package config

import (
	"fmt"
	"slices"
	"strings"
)

// Where a Setting's value comes from.
const (
	SourceDefault = "default"
	SourceFile    = "file"
)

// Setting is one key with its effective value, as `config list` shows it.
type Setting struct {
	Key    string // dotted
	Value  any    // bool, int, or string (SoundRef)
	Source string // SourceDefault or SourceFile

	Project string // the folder of a Project Sound (key project.sound); "" for every other key
}

// Settings lists every key, in the order of Keys, with the Sound of each Event (REQ-Alert-002);
// an Agent is listed when the file names it.
func (c Config) Settings() []Setting {
	keys := []string{keySoundEnabled, keySoundDefault, keySoundDone, keySoundWaiting, keySoundError,
		keyDesktopOn, keyEventDone, keyEventWaiting, keyEventError, keyCooldown, keyTrayCounts}
	for _, key := range phoneKeys {
		// The Channel name has no default: it is listed once there is one.
		if key != keyPhoneChannel || c.Phone.Channel != "" {
			keys = append(keys, key)
		}
	}
	keys = append(keys, keyUpdateCheck)
	agents := make([]string, 0, len(c.Agents))
	for id := range c.Agents {
		agents = append(agents, agentKey(id))
	}
	slices.Sort(agents)

	var settings []Setting
	for _, key := range append(keys, agents...) {
		value, _ := Get(c, key) // every key here is a valid one
		source := SourceDefault
		if c.fromFile[key] {
			source = SourceFile
		}
		settings = append(settings, Setting{Key: key, Value: value, Source: source})
	}
	for _, p := range c.Projects {
		settings = append(settings, Setting{Key: keyProjectSound, Value: string(p.Sound), Source: SourceFile, Project: p.Folder})
	}
	return settings
}

// EventDefaultSound is the Sound an Event plays when the user chose none, neither for it nor as
// the default Sound (REQ-Alert-002): done chime, waiting bell, error chime. event is "done",
// "waiting" or "error"; any other name gets chime. A method, so that alert, which reads the
// settings from cli.Env and doesn't import config, can ask for it.
func (Config) EventDefaultSound(event string) SoundRef {
	if event == "waiting" {
		return bell
	}
	return chime
}

// EventSound is the Sound an Event plays (SPEC-Alert-001 Sound resolution): its own if the file
// sets it, else sound.default if the file sets it, else its Event default Sound. event is "done",
// "waiting" or "error".
func (c Config) EventSound(event string) SoundRef {
	var own *SoundRef
	switch event {
	case "done":
		own = c.Sound.Done
	case "waiting":
		own = c.Sound.Waiting
	case "error":
		own = c.Sound.Error
	}
	switch {
	case own != nil:
		return *own
	case c.fromFile[keySoundDefault]:
		return c.Sound.Default
	}
	return c.EventDefaultSound(event)
}

// Get returns a key's effective value: bool, int, or string (SoundRef). The Sound of an Event
// follows EventSound, and the Channel name comes masked. An unknown key is an *Error with CodeKey.
func Get(c Config, key string) (any, error) {
	switch key {
	case keySoundEnabled:
		return c.Sound.Enabled, nil
	case keySoundDefault:
		return string(c.Sound.Default), nil
	case keySoundDone, keySoundWaiting, keySoundError:
		return string(c.EventSound(strings.TrimPrefix(key, keySound+"."))), nil
	case keyDesktopOn:
		return c.DesktopNotification.Enabled, nil
	case keyEventDone:
		return c.Events.Done, nil
	case keyEventWaiting:
		return c.Events.Waiting, nil
	case keyEventError:
		return c.Events.Error, nil
	case keyCooldown:
		return c.CooldownSeconds, nil
	case keyTrayCounts:
		return c.Tray.TaskbarCounts, nil
	case keyUpdateCheck:
		return c.Update.Check, nil
	case keyPhoneOn:
		return c.Phone.Enabled, nil
	case keyPhoneChannel:
		// Never in full: what `config get` and `config list` print gets pasted (D23).
		return MaskChannel(c.Phone.Channel), nil
	case keyPhoneDone:
		return c.Phone.Events.Done, nil
	case keyPhoneWaiting:
		return c.Phone.Events.Waiting, nil
	case keyPhoneError:
		return c.Phone.Events.Error, nil
	case keyPhoneShowProject:
		return c.Phone.ShowProject, nil
	case keyPhoneServer:
		return c.Phone.Server, nil
	}
	if id, ok := agentOf(key); ok && isAgentID(id) {
		return c.Agents[id].Muted, nil
	}
	return nil, unknownKey(key)
}

func unknownKey(key string) *Error {
	return &Error{Code: CodeKey, Message: fmt.Sprintf("unknown key %q", key)}
}

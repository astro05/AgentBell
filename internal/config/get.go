// SPDX-License-Identifier: MIT

package config

import (
	"fmt"
	"slices"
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
}

// Settings lists every key that has a value of its own, in the order of Keys. The Sound of one
// Event is listed when it is set, and an Agent when the file names it.
func (c Config) Settings() []Setting {
	keys := []string{keySoundEnabled, keySoundDefault}
	for _, event := range []struct {
		key string
		ref *SoundRef
	}{{keySoundDone, c.Sound.Done}, {keySoundWaiting, c.Sound.Waiting}, {keySoundError, c.Sound.Error}} {
		if event.ref != nil {
			keys = append(keys, event.key)
		}
	}
	keys = append(keys, keyDesktopOn, keyEventDone, keyEventWaiting, keyEventError, keyCooldown)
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
	return settings
}

// Get returns a key's effective value: bool, int, or string (SoundRef). The Sound of an Event
// that has none of its own is the default Sound. An unknown key is an *Error with CodeKey.
func Get(c Config, key string) (any, error) {
	event := func(ref *SoundRef) string {
		if ref == nil {
			return string(c.Sound.Default)
		}
		return string(*ref)
	}
	switch key {
	case keySoundEnabled:
		return c.Sound.Enabled, nil
	case keySoundDefault:
		return string(c.Sound.Default), nil
	case keySoundDone:
		return event(c.Sound.Done), nil
	case keySoundWaiting:
		return event(c.Sound.Waiting), nil
	case keySoundError:
		return event(c.Sound.Error), nil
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
	}
	if id, ok := agentOf(key); ok && isAgentID(id) {
		return c.Agents[id].Muted, nil
	}
	return nil, unknownKey(key)
}

func unknownKey(key string) *Error {
	return &Error{Code: CodeKey, Message: fmt.Sprintf("unknown key %q", key)}
}

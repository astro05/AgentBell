// SPDX-License-Identifier: MIT

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"

	"github.com/tailscale/hujson"
)

// Load reads the config file at path. It never fails: a missing or empty file gives the defaults
// and no problems, and anything in the file that can't be used is left out and reported.
func Load(path string) (Config, []Problem) {
	l := loader{config: defaults()}
	l.config.fromFile = map[string]bool{}
	if path == "" { // no config folder on this machine (SPEC-001 EC-21)
		return l.config, nil
	}
	text, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return l.config, nil
	}
	if err != nil {
		l.problem("", CodeParse, "the file can't be read: "+reason(err)+"; using the defaults")
		return l.config, l.problems
	}
	doc, err := parse(text)
	var bad *syntaxError
	switch {
	case errors.As(err, &bad) && bad.line == 0:
		l.problem("", CodeParse, "the file must hold one JSON object; using the defaults")
	case err != nil:
		l.problem("", CodeParse, fmt.Sprintf("the file is not valid JSON at %v; using the defaults", err))
	case doc.root != nil:
		l.root(doc.root)
	}
	return l.config, l.problems
}

// reason is the OS's own reason for a failed file operation, without the file's path.
func reason(err error) string {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err.Error()
	}
	var linkErr *os.LinkError
	if errors.As(err, &linkErr) {
		return linkErr.Err.Error()
	}
	return err.Error()
}

// loader turns a document into a Config, one member at a time, in the order of the file.
type loader struct {
	config   Config
	problems []Problem
}

func (l *loader) problem(key, code, message string) {
	l.problems = append(l.problems, Problem{Key: key, Code: code, Message: message})
}

func (l *loader) unknown(key string) {
	l.problem(key, CodeKey, "not a setting of this AgentBell; ignored")
}

func (l *loader) root(root *hujson.Object) {
	c := &l.config
	for _, m := range root.Members {
		switch key := name(m); key {
		case keyVersion:
			l.version(m.Value)
		case keySound:
			l.members(m.Value, key, func(name string, v hujson.Value) {
				switch key := key + "." + name; name {
				case keyEnabled:
					l.bool(v, key, &c.Sound.Enabled)
				case keyDefault:
					if ref, ok := l.ref(v, key, `using "chime"`); ok {
						c.Sound.Default = ref
					}
				case keyDone:
					c.Sound.Done = l.eventRef(v, key)
				case keyWaiting:
					c.Sound.Waiting = l.eventRef(v, key)
				case keyError:
					c.Sound.Error = l.eventRef(v, key)
				default:
					l.unknown(key)
				}
			})
		case keyDesktop:
			l.members(m.Value, key, func(name string, v hujson.Value) {
				if name != keyEnabled {
					l.unknown(key + "." + name)
					return
				}
				l.bool(v, keyDesktopOn, &c.DesktopNotification.Enabled)
			})
		case keyEvents:
			l.members(m.Value, key, func(name string, v hujson.Value) {
				switch key := key + "." + name; name {
				case keyDone:
					l.bool(v, key, &c.Events.Done)
				case keyWaiting:
					l.bool(v, key, &c.Events.Waiting)
				case keyError:
					l.bool(v, key, &c.Events.Error)
				default:
					l.unknown(key)
				}
			})
		case keyCooldown:
			l.cooldown(m.Value)
		case keyAgents:
			l.members(m.Value, key, l.agent)
		case keyProjects:
			l.projects(m.Value)
		case keyPhone:
			l.phone(m.Value)
		case keyTray:
			l.members(m.Value, key, func(name string, v hujson.Value) {
				if name != keyTaskbar {
					l.unknown(key + "." + name)
					return
				}
				l.bool(v, keyTrayCounts, &c.Tray.TaskbarCounts)
			})
		case keyUpdate:
			l.members(m.Value, key, func(name string, v hujson.Value) {
				if name != keyCheck {
					l.unknown(key + "." + name)
					return
				}
				l.bool(v, keyUpdateCheck, &c.Update.Check)
			})
		default:
			l.unknown(key)
		}
	}
}

// version checks the file's schema version. A newer file is read for the keys this release
// knows (SPEC-001 §3.4).
func (l *loader) version(v hujson.Value) {
	n, ok := whole(v)
	switch {
	case !ok || n < 1:
		l.problem(keyVersion, CodeValue, "must be a whole number, 1 or more; taken as 1")
	case n > version:
		l.problem("", CodeNewer, "the file was written by a newer AgentBell; this one uses the settings it knows")
	}
}

func (l *loader) cooldown(v hujson.Value) {
	n, ok := whole(v)
	if !ok || n < minCooldown || n > maxCooldown {
		l.problem(keyCooldown, CodeValue, fmt.Sprintf("must be a whole number from %d to %d; using %d",
			minCooldown, maxCooldown, l.config.CooldownSeconds))
		return
	}
	l.config.CooldownSeconds = n
	l.config.fromFile[keyCooldown] = true
}

// agent reads one member of "agents": an Agent ID and that Agent's settings.
func (l *loader) agent(id string, v hujson.Value) {
	key := keyAgents + "." + id
	if !isAgentID(id) {
		l.problem(key, CodeValue, "an Agent ID has lower-case letters, digits and single hyphens, like claude-code; ignored")
		return
	}
	var settings AgentSettings
	if !l.members(v, key, func(name string, v hujson.Value) {
		if name != keyMuted {
			l.unknown(key + "." + name)
			return
		}
		l.bool(v, agentKey(id), &settings.Muted)
	}) {
		return
	}
	if l.config.Agents == nil {
		l.config.Agents = map[string]AgentSettings{}
	}
	l.config.Agents[id] = settings
}

// members calls each for every member of v. When v is not an object, key gets a problem instead,
// and members returns false.
func (l *loader) members(v hujson.Value, key string, each func(name string, v hujson.Value)) bool {
	obj, ok := v.Value.(*hujson.Object)
	if !ok {
		l.problem(key, CodeValue, "must be an object { … }; ignored")
		return false
	}
	for _, m := range obj.Members {
		each(name(m), m.Value)
	}
	return true
}

func (l *loader) bool(v hujson.Value, key string, into *bool) {
	lit, _ := v.Value.(hujson.Literal)
	if kind := lit.Kind(); kind != 't' && kind != 'f' {
		l.problem(key, CodeValue, fmt.Sprintf("must be true or false; using %t", *into))
		return
	}
	*into = lit.Bool()
	l.config.fromFile[key] = true
}

// ref reads a SoundRef. fallback says what stands in for one that can't be used.
func (l *loader) ref(v hujson.Value, key, fallback string) (SoundRef, bool) {
	lit, _ := v.Value.(hujson.Literal)
	ref := SoundRef(lit.String())
	if lit.Kind() != '"' || !ref.valid() {
		l.problem(key, CodeValue, "must be "+soundChoices()+" or the full path of a .wav file; "+fallback)
		return "", false
	}
	l.config.fromFile[key] = true
	return ref, true
}

// eventRef reads the SoundRef of one Event; nil when the file's value can't be used.
func (l *loader) eventRef(v hujson.Value, key string) *SoundRef {
	ref, ok := l.ref(v, key, "using "+keySoundDefault+", else the Event's default Sound")
	if !ok {
		return nil
	}
	return &ref
}

// whole reads v as a whole number written in plain digits.
func whole(v hujson.Value) (int, bool) {
	lit, _ := v.Value.(hujson.Literal)
	if lit.Kind() != '0' {
		return 0, false
	}
	n, err := strconv.Atoi(string(lit))
	return n, err == nil
}

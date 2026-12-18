// SPDX-License-Identifier: MIT

package alert

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/astro05/AgentBell/internal/alert/sound"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/doctor"
)

// Host is what the Alert doctor section reads of the machine, besides its usable players and
// notifiers: cmd/agentbell fills it in; tests give their own.
type Host struct {
	GOOS       string // runtime.GOOS
	WSL        bool   // platform.IsWSL
	PowerShell string // in WSL: the Windows host's powershell.exe (platform.HostPowerShell); "" when none is found
	AppID      string // on Windows: the state of the toast app ID (desktop.AppIDState)
	Scheme     string // on Windows: the state of the agentbell: URL scheme (desktop.SchemeState)
}

// The players and notifiers each kind of machine has, in the order they are tried (§3.1).
func candidates(h Host) (players, notifiers []string) {
	switch {
	case h.GOOS == "windows":
		return []string{"PlaySound"}, []string{"toast", "PowerShell"}
	case h.GOOS == "darwin":
		return []string{"afplay"}, []string{"osascript"}
	case h.GOOS == "linux" && h.WSL:
		return []string{"paplay", "powershell.exe"}, []string{"powershell.exe"}
	case h.GOOS == "linux":
		return []string{"pw-play", "paplay", "aplay"}, []string{"D-Bus", "notify-send"}
	}
	return nil, nil
}

// What to do when no player is usable, per kind of machine.
const (
	linuxPlayerHint = "Install one of: pw-play (PipeWire), paplay (PulseAudio), aplay (ALSA)"
	wslPlayerHint   = "Use WSLg (wsl --update), or turn Windows interop on so that powershell.exe is found"
	scriptEditor    = "allow Script Editor in System Settings › Notifications: macOS shows AgentBell's notifications as Script Editor's"
)

// DoctorSection returns the Alert section of `agentbell doctor` for the run that env describes:
// the Sounds, the players and notifiers, and the settings that decide what an Alert does. It
// plays nothing and shows nothing.
func (a *Alerter) DoctorSection(env cli.Env) doctor.Section {
	return doctor.Func("Alert", func(context.Context) []doctor.Item {
		h := a.deps.Host(env)
		c := env.Config
		var items []doctor.Item
		add := func(label, value string, status doctor.ItemStatus, hint string) {
			items = append(items, doctor.Item{Label: label, Value: value, Status: status, Hint: hint})
		}

		// The Sounds.
		if c.Sound.Enabled {
			add("Sound", "on", doctor.StatusOK, "")
		} else {
			add("Sound", "off", doctor.StatusInfo, "agentbell config set sound.enabled true")
		}
		value, status, hint := soundStatus(string(c.Sound.Default), "each Event's default Sound")
		add("Sound default", value, status, hint)
		for _, e := range []Event{EventDone, EventWaiting, EventError} {
			label := "Event " + string(e)
			if !eventOn(env, e) {
				add(label, "off", doctor.StatusInfo, "agentbell config set events."+string(e)+" true")
				continue
			}
			ref := soundRef(env, e)
			value, status, hint := soundStatus(ref, string(c.EventDefaultSound(string(e))))
			add(label, "on, Sound "+value, status, hint)
		}

		// The players.
		players, notifiers := candidates(h)
		usable := names(a.deps.Players(env), Player.Name)
		for _, p := range players {
			if slices.Contains(usable, p) {
				add("Player "+p, "usable", doctor.StatusOK, "")
			} else {
				add("Player "+p, "not usable here", doctor.StatusInfo, "")
			}
		}
		if len(usable) == 0 {
			status := doctor.StatusProblem
			if !c.Sound.Enabled {
				status = doctor.StatusInfo
			}
			hint := ""
			switch {
			case h.GOOS == "linux" && h.WSL:
				hint = wslPlayerHint
			case h.GOOS == "linux":
				hint = linuxPlayerHint
			}
			add("Players", "none usable: an Alert rings the terminal bell instead", status, hint)
		}

		// The notifiers.
		on := c.DesktopNotification.Enabled
		if on {
			add("Desktop notification", "on", doctor.StatusOK, "")
		} else {
			add("Desktop notification", "off", doctor.StatusInfo, "agentbell config set desktopNotification.enabled true")
		}
		shown := names(a.deps.Notifiers(env), Notifier.Name)
		for _, n := range notifiers {
			if slices.Contains(shown, n) {
				add("Notifier "+n, "usable", doctor.StatusOK, "")
			} else {
				add("Notifier "+n, "not usable here", doctor.StatusInfo, "")
			}
		}
		if len(shown) == 0 {
			status := doctor.StatusInfo
			if on {
				status = doctor.StatusWarn
			}
			add("Notifiers", "none usable: no Desktop notification can be shown", status, "")
		}

		// What only one kind of machine has.
		switch {
		case h.GOOS == "windows":
			add(appIDItem(h.AppID))
			add(schemeItem(h.Scheme))
		case h.GOOS == "darwin":
			add("Script Editor", "macOS asks once whether Script Editor may show notifications", doctor.StatusInfo, scriptEditor)
		case h.WSL && h.PowerShell != "":
			add("Windows host", h.PowerShell, doctor.StatusOK, "")
		case h.WSL:
			add("Windows host", "powershell.exe not found: Windows interop is off, or C: isn't mounted", doctor.StatusWarn,
				"turn interop on in /etc/wsl.conf ([interop] enabled=true), then run: wsl --shutdown")
		}

		add("Cooldown", fmt.Sprintf("%d s", c.CooldownSeconds), doctor.StatusInfo, "")

		// The Mute in effect, and the Session state the Tray reads (0.10.0).
		add("Mute", muteValue(ReadMute(env.Dirs, env.Now()), env.Now()), doctor.StatusInfo, "")
		if err := sessionsWritable(env.Dirs.State); err != nil {
			add("Sessions", "can't be written: the Tray can't show the Agents ("+err.Error()+")", doctor.StatusWarn, "")
		} else {
			add("Sessions", "writable", doctor.StatusOK, "")
		}
		return items
	})
}

// soundStatus says whether the Sound that ref names can be played: a built-in one always can; a
// file must exist and be a WAV file AgentBell plays. A file that can't is a warning: fallback, the
// Event default Sound, plays in its place (REQ-Alert-002).
func soundStatus(ref, fallback string) (value string, status doctor.ItemStatus, hint string) {
	if _, ok := sound.BuiltIn(ref); ok {
		return ref + " (built-in)", doctor.StatusOK, ""
	}
	if _, err := sound.File(ref); err != nil {
		reason := "the file can't be used"
		if coded := (*sound.Error)(nil); errors.As(err, &coded) {
			reason = coded.Err.Error()
		}
		return ref + ": " + reason + " (" + sound.CodeSoundFile + ")", doctor.StatusWarn,
			fallback + " plays instead; choose another file, or a built-in Sound: " + strings.Join(sound.Names(), ", ")
	}
	return ref, doctor.StatusOK, ""
}

// appIDItem is the item of the toast app ID's state.
func appIDItem(state string) (label, value string, status doctor.ItemStatus, hint string) {
	switch {
	case state == "registered":
		return "Toast app ID", "registered", doctor.StatusOK, ""
	case state == "not registered":
		return "Toast app ID", "not registered yet: Windows gets it with the first Desktop notification", doctor.StatusInfo, "agentbell test shows one"
	case strings.TrimSpace(state) == "":
		return "Toast app ID", "unknown", doctor.StatusInfo, ""
	}
	return "Toast app ID", state, doctor.StatusWarn, ""
}

// schemeItem is the doctor's line of the agentbell: URL scheme, which makes toasts clickable.
func schemeItem(state string) (label, value string, status doctor.ItemStatus, hint string) {
	switch {
	case state == "registered":
		return "URL scheme", "agentbell: registered: a click on a notification goes to its agent", doctor.StatusInfo, ""
	case state == "not registered":
		return "URL scheme", "agentbell: not registered yet: Windows gets it with the first notification of an agent", doctor.StatusInfo, ""
	case strings.TrimSpace(state) == "":
		return "URL scheme", "unknown", doctor.StatusInfo, ""
	}
	return "URL scheme", "agentbell: " + state, doctor.StatusWarn, "the next notification of an agent registers it for this program"
}

// names lists the names of things.
func names[T any](things []T, name func(T) string) []string {
	got := make([]string, 0, len(things))
	for _, t := range things {
		got = append(got, name(t))
	}
	return got
}

// muteValue is the Mute in effect as the doctor shows it: "muted until 14:30", the projects
// muted, or "not muted".
func muteValue(m Mute, now time.Time) string {
	var parts []string
	if !m.Until.IsZero() {
		parts = append(parts, "muted until "+ClockTime(m.Until, now))
	}
	for _, p := range m.Projects {
		parts = append(parts, p.Project+" muted until "+ClockTime(p.Until, now))
	}
	if len(parts) == 0 {
		return "not muted"
	}
	return strings.Join(parts, "; ")
}

// sessionsWritable checks that a Session file can be written in <state>/sessions, leaving
// nothing behind.
func sessionsWritable(state string) error {
	if state == "" {
		return errors.New("there is no state folder")
	}
	dir := filepath.Join(state, sessionsDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".doctor-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	return os.Remove(name)
}

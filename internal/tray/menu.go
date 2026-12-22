// SPDX-License-Identifier: MIT

package tray

import (
	"fmt"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/config"
	"github.com/astro05/AgentBell/internal/tray/host"
	"github.com/astro05/AgentBell/internal/tray/icon"
)

// The labels of the menu (§3.1 "Menu").
const (
	labelNoAgents   = "No agents"
	labelClearDone  = "Clear done"
	labelMute       = "Mute"
	labelFor30      = "30 minutes"
	labelFor1h      = "1 hour"
	labelTomorrow   = "Until tomorrow"
	labelProjects   = "Projects"
	labelSettings   = "Settings"
	labelMute30     = "Mute 30 min"
	labelMute1h     = "Mute 1 hour"
	labelMuteTmrw   = "Mute until tomorrow"
	labelUnmute     = "Unmute"
	labelSound      = "Sound"
	labelSoundMenu  = "Default Sound"
	labelDefault    = "Default"
	labelDesktop    = "Desktop notifications"
	labelDoctor     = "Run doctor"
	labelAgents     = "Agents"
	labelChecking   = "Checking…"
	labelNoAgent    = "No agents found"
	labelConnectAll = "Connect all"
	labelAllOK      = "All connected"
	labelUpdate     = "Update AgentBell…"
	labelCheck      = "Check for updates"
	labelCounts     = "Counts on taskbar"
	labelVSCode     = "VS Code terminal tabs"
	labelLogin      = "Start with login"
	labelPhone      = "Phone alerts"
	labelPhoneOn    = "On"
	labelPhoneDone  = "Also when an agent finishes"
	labelPhoneName  = "Channel name…"
	labelQuit       = "Quit"
)

// id is the stable menu id of an action: the same action keeps its id while the menu changes
// around it, so a click always means what was shown.
func (s *state) id(name string, action func()) int {
	n, ok := s.ids[name]
	if !ok {
		n = len(s.ids) + 1
		s.ids[name] = n
	}
	s.actions[n] = action
	return n
}

// menu is the Card and the tray menu (D5, D14), from the state as last polled. s.mu is held.
func (s *state) menu(at time.Time) []host.Item {
	v := s.view
	sep := host.Item{Separator: true}
	items := []host.Item{{Label: v.Summary, Disabled: true}}
	if v.Muted {
		items = append(items, host.Item{Label: "🔕 Muted until " + v.MutedUntil, Disabled: true})
	}
	if at.Before(s.errUntil) {
		items = append(items, host.Item{Label: s.errText, Disabled: true})
	}
	items = append(items, sep)

	// The rows, the most urgent first, each with its state dot; no group headers (D14).
	groups := []struct {
		rows []Row
		more int
	}{{v.Waiting, v.More[1]}, {v.Running, v.More[0]}, {v.Done, v.More[2]}}
	empty := true
	for _, g := range groups {
		for _, r := range g.rows {
			empty = false
			label := r.label()
			if f := s.flashOf(r.Key, at); f != "" {
				label = strings.TrimSuffix(label, " "+r.Hint) + " " + f
			}
			key, st := r.Key, r.State
			items = append(items, host.Item{
				ID: s.id("row:"+key, func() { s.goTo(key) }), Label: label,
				Image: func(size int) *image.NRGBA { return icon.Dot(st, size) },
			})
		}
		if g.more > 0 {
			items = append(items, host.Item{Label: fmt.Sprintf("… and %d more", g.more), Disabled: true})
		}
	}
	if empty {
		items = append(items, host.Item{Label: labelNoAgents, Disabled: true})
	}
	if len(v.Done) > 0 {
		items = append(items, host.Item{ID: s.id("clear-done", s.clearDone), Label: labelClearDone})
	}
	items = append(items, sep)

	items = append(items, host.Item{Label: labelMute, Children: []host.Item{
		{ID: s.id("mute:30m", func() { s.muteFor("", "", alert.Mute30m) }), Label: labelFor30},
		{ID: s.id("mute:1h", func() { s.muteFor("", "", alert.Mute1h) }), Label: labelFor1h},
		{ID: s.id("mute:tomorrow", func() { s.muteFor("", "", alert.MuteTomorrow) }), Label: labelTomorrow},
		sep,
		{ID: s.id("unmute", func() { s.unmute("") }), Label: labelUnmute, Disabled: s.mute.Until.IsZero()},
	}})
	if projects := s.projectsMenu(at); len(projects) > 0 {
		items = append(items, host.Item{Label: labelProjects, Children: projects})
	}

	c := s.config
	var sounds []host.Item
	for _, ref := range s.soundChoices(false) {
		sounds = append(sounds, host.Item{
			ID:    s.id("sound.default:"+ref, func() { s.setting("sound.default", ref); s.preview(ref) }),
			Label: soundLabel(ref), Checkable: true, Checked: string(c.Sound.Default) == ref,
		})
	}
	settings := []host.Item{
		{ID: s.id("sound.enabled", func() {
			s.setting("sound.enabled", fmt.Sprint(!s.configNow().Sound.Enabled))
		}), Label: labelSound, Checkable: true, Checked: c.Sound.Enabled},
		{Label: labelSoundMenu, Children: sounds},
		{ID: s.id("desktop", func() {
			s.setting("desktopNotification.enabled", fmt.Sprint(!s.configNow().DesktopNotification.Enabled))
		}), Label: labelDesktop, Checkable: true, Checked: c.DesktopNotification.Enabled},
	}
	if s.t.deps.GOOS == "windows" { // the taskbar strip is Windows' only (D16, D19)
		settings = append(settings, host.Item{ID: s.id("tray.taskbarCounts", func() {
			s.setting("tray.taskbarCounts", fmt.Sprint(!s.configNow().Tray.TaskbarCounts))
		}), Label: labelCounts, Checkable: true, Checked: c.Tray.TaskbarCounts})
	}
	settings = append(settings, s.phoneMenu())
	if item, ok := s.vscodeItem(); ok {
		settings = append(settings, item)
	}
	settings = append(settings,
		sep,
		s.agentsMenu(),
		host.Item{ID: s.id("update", s.runUpdate), Label: labelUpdate},
		host.Item{ID: s.id("update.check", func() {
			s.setting("update.check", fmt.Sprint(!s.configNow().Update.Check))
		}), Label: labelCheck, Checkable: true, Checked: c.Update.Check},
		sep,
		host.Item{ID: s.id("login", s.toggleLogin), Label: labelLogin, Checkable: true, Checked: s.autostart},
		host.Item{ID: s.id("doctor", s.runDoctor), Label: labelDoctor},
	)
	if s.newer != "" {
		items = append(items, host.Item{ID: s.id("update-notice", s.runUpdate), Label: updateTo(s.newer) + "…"})
	}
	items = append(items, host.Item{Label: labelSettings, Children: settings})
	items = append(items, sep, host.Item{ID: s.id("quit", s.quit), Label: labelQuit})
	return items
}

// phoneMenu is Settings › Phone alerts (D26). The Channel name is never read or shown here: the
// window that shows it is a process of its own (SPEC-Alert-002).
func (s *state) phoneMenu() host.Item {
	c := s.config
	return host.Item{Label: labelPhone, Children: []host.Item{
		{ID: s.id("phone.enabled", func() {
			if s.configNow().Phone.Enabled {
				s.setting(config.PhoneEnabledKey, "false")
				return
			}
			// Turning them on makes the name, sends the test alert and shows the window with
			// the name to type into the ntfy app: the window's work, not the menu's.
			s.phoneWindow("--on")
		}), Label: labelPhoneOn, Checkable: true, Checked: c.Phone.Enabled},
		{ID: s.id("phone.events.done", func() {
			s.setting("phone.events.done", fmt.Sprint(!s.configNow().Phone.Events.Done))
		}), Label: labelPhoneDone, Checkable: true, Checked: c.Phone.Events.Done},
		{ID: s.id("phone.window", func() { s.phoneWindow() }), Label: labelPhoneName},
	}}
}

// phoneWindow starts `agentbell phone window`, with flags, as a process of its own.
func (s *state) phoneWindow(flags ...string) {
	exe, err := s.t.deps.Exe()
	if err == nil {
		err = s.t.deps.Start(append([]string{exe, "phone", "window"}, flags...))
	}
	if err != nil {
		s.setError("the Phone alerts window can't be opened: " + err.Error())
	}
	s.mu.Lock()
	s.confAt = fileStamp{} // the window may change the config: read it again
	s.mu.Unlock()
}

// agentsMenu is Settings › Agents (D17): each Agent `status` lists, checked when connected,
// one that isn't connects on a click, then Connect all. Its label counts them.
func (s *state) agentsMenu() host.Item {
	if !s.agentsKnown {
		return host.Item{Label: labelAgents, Children: []host.Item{{Label: labelChecking, Disabled: true}}}
	}
	var items []host.Item
	var missing []string
	connected := 0
	for _, a := range s.agents {
		id := a.ID
		it := host.Item{ID: s.id("agent:"+id, func() { s.connect([]string{id}) }), Label: a.Name, Checkable: true}
		switch {
		case a.connected():
			it.Checked = true
			connected++
		case a.Problem != "":
			it.Label += " — can't read its settings"
			it.Disabled = true
		case a.Hook == "absent":
			it.Label += " — connect"
			missing = append(missing, id)
		default:
			it.Label += " — update its hook"
			missing = append(missing, id)
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		items = append(items, host.Item{Label: labelNoAgent, Disabled: true})
	}
	items = append(items, host.Item{Separator: true})
	if len(missing) > 0 {
		ids := missing
		items = append(items, host.Item{ID: s.id("agents:connect-all", func() { s.connect(ids) }),
			Label: fmt.Sprintf("%s (%d)", labelConnectAll, len(missing))})
	} else {
		items = append(items, host.Item{Label: labelAllOK, Disabled: true})
	}
	label := fmt.Sprintf("%s · %d connected", labelAgents, connected)
	if len(missing) > 0 {
		label += fmt.Sprintf(", %d to connect", len(missing))
	}
	return host.Item{Label: label, Children: items}
}

// projectsMenu is a submenu per project of the listed Sessions, by place.
func (s *state) projectsMenu(at time.Time) []host.Item {
	type project struct{ name, place, folder string }
	var list []project
	for _, session := range s.sessions {
		if session.Place == "" || slices.ContainsFunc(list, func(p project) bool { return p.place == session.Place }) {
			continue
		}
		list = append(list, project{session.Project, session.Place, session.Folder})
	}
	slices.SortFunc(list, func(a, b project) int { return strings.Compare(a.name+a.place, b.name+b.place) })
	var items []host.Item
	for _, p := range list {
		var until time.Time
		for _, m := range s.mute.Projects {
			if m.Place == p.place && at.Before(m.Until) {
				until = m.Until
			}
		}
		children := []host.Item{
			{ID: s.id("project:"+p.place+":mute:30m", func() { s.muteFor(p.place, p.name, alert.Mute30m) }), Label: labelMute30},
			{ID: s.id("project:"+p.place+":mute:1h", func() { s.muteFor(p.place, p.name, alert.Mute1h) }), Label: labelMute1h},
			{ID: s.id("project:"+p.place+":mute:tomorrow", func() { s.muteFor(p.place, p.name, alert.MuteTomorrow) }), Label: labelMuteTmrw},
			{ID: s.id("project:"+p.place+":unmute", func() { s.unmute(p.place) }), Label: labelUnmute, Disabled: until.IsZero()},
		}
		if !until.IsZero() {
			children = append([]host.Item{{Label: "muted until " + alert.ClockTime(until, at), Checkable: true, Checked: true, Disabled: true}}, children...)
		}
		if p.folder != "" {
			current, has := s.config.ProjectSound(p.folder)
			sounds := []host.Item{{
				ID:    s.id("project:"+p.place+":sound:default", func() { s.projectSound(p.folder, "") }),
				Label: labelDefault, Checkable: true, Checked: !has,
			}}
			for _, ref := range s.soundChoices(true) {
				sounds = append(sounds, host.Item{
					ID:    s.id("project:"+p.place+":sound:"+ref, func() { s.projectSound(p.folder, ref); s.preview(ref) }),
					Label: soundLabel(ref), Checkable: true, Checked: has && string(current) == ref,
				})
			}
			children = append(children, host.Item{Separator: true}, host.Item{Label: labelSound, Children: sounds})
		}
		name := p.name
		if !until.IsZero() {
			name += " 🔕"
		}
		items = append(items, host.Item{Label: name, Children: children})
	}
	return items
}

// soundChoices are the Sounds a menu offers: the built-in ones, and the user's own WAV files the
// config names.
func (s *state) soundChoices(withProjects bool) []string {
	var out []string
	for _, r := range config.BuiltInSounds() {
		out = append(out, string(r))
	}
	add := func(ref string) {
		if ref != "" && !slices.Contains(out, ref) {
			out = append(out, ref)
		}
	}
	c := s.config
	add(string(c.Sound.Default))
	if withProjects {
		for _, r := range []*config.SoundRef{c.Sound.Done, c.Sound.Waiting, c.Sound.Error} {
			if r != nil {
				add(string(*r))
			}
		}
		for _, p := range c.Projects {
			add(string(p.Sound))
		}
	}
	return out
}

// soundLabel is a Sound as the menu names it: a file by its name.
func soundLabel(ref string) string {
	if config.SoundRef(ref).BuiltIn() {
		return ref
	}
	return filepath.Base(ref)
}

// preview plays ref once, the way `agentbell test --sound` plays it, so that a Sound picked in a
// menu is heard (D20). It runs on its own: the menu doesn't wait for it, and what it reports is
// not shown.
func (s *state) preview(ref string) {
	exe, err := s.t.deps.Exe()
	if err != nil {
		return
	}
	go func() {
		_, _ = s.t.deps.Run(s.ctx, []string{exe, "test", "--sound", ref, "--no-notification", "--json"})
	}()
}

// configNow reads the config file again: a click acts on what the file holds now.
func (s *state) configNow() config.Config {
	c, _ := config.Load(s.env.Dirs.ConfigFile)
	return c
}

// setting is a quick setting through config.Set (D10).
func (s *state) setting(key, value string) {
	if err := config.Set(s.env.Dirs.ConfigFile, key, value); err != nil {
		s.setError(err.Error())
	}
	s.mu.Lock()
	s.confAt = fileStamp{}
	s.mu.Unlock()
}

// projectSound sets or, with ref "", removes a project's Project Sound.
func (s *state) projectSound(folder, ref string) {
	var err error
	if ref == "" {
		err = config.UnsetProject(s.env.Dirs.ConfigFile, folder)
	} else {
		err = config.SetProject(s.env.Dirs.ConfigFile, folder, ref)
	}
	if err != nil {
		s.setError(err.Error())
	}
	s.mu.Lock()
	s.confAt = fileStamp{}
	s.mu.Unlock()
}

// Seams for tests of the Mute clicks (AC-10).
var (
	setMute   = alert.SetMute
	clearMute = alert.ClearMute
)

func (s *state) muteFor(place, project string, d alert.MuteFor) {
	if err := setMute(s.env.Dirs, place, project, alert.MuteEnd(d, s.env.Now())); err != nil {
		s.setError(err.Error())
	}
}

func (s *state) unmute(place string) {
	if err := clearMute(s.env.Dirs, place); err != nil {
		s.setError(err.Error())
	}
}

// clearDone deletes the Done and Error Sessions' files (D6).
func (s *state) clearDone() {
	s.mu.Lock()
	var keys []string
	for key, session := range s.sessions {
		if session.Event == alert.EventDone || session.Event == alert.EventError {
			keys = append(keys, key)
		}
	}
	s.mu.Unlock()
	for _, key := range keys {
		_ = alert.RemoveSession(s.env.Dirs, key)
	}
}

func (s *state) runDoctor() {
	exe, err := s.t.deps.Exe()
	if err == nil {
		err = s.t.deps.Doctor(s.env, exe)
	}
	if err != nil {
		s.setError(err.Error())
	}
}

func (s *state) runUpdate() {
	exe, err := s.t.deps.Exe()
	if err == nil {
		err = s.t.deps.Update(s.env, exe)
	}
	if err != nil {
		s.setError(err.Error())
	}
}

func (s *state) toggleLogin() {
	entry := autostartFor(s.t.deps.GOOS, s.env)
	var err error
	if entry.exists() {
		err = entry.remove()
	} else {
		var exe string
		if exe, err = s.t.deps.Exe(); err == nil {
			err = entry.set(exe)
		}
	}
	if err != nil {
		s.setError(autostartError(err).Error())
	}
}

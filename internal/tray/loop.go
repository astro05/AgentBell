// SPDX-License-Identifier: MIT

package tray

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/config"
	"github.com/astro05/AgentBell/internal/platform"
	"github.com/astro05/AgentBell/internal/tray/host"
	"github.com/astro05/AgentBell/internal/tray/icon"
)

// The times of the Tray's loop (D4, D6, §4.2).
const (
	pollEvery  = time.Second
	doneFor    = 30 * time.Minute // a Done row shows this long after its Event
	activeFor  = 12 * time.Hour   // a Running or Waiting Session with no Event for this long is dropped
	flashFor   = 5 * time.Second  // a row's "(can't bring forward)", the header's error
	claimFile  = "starting"
	claimStale = 5 * time.Second
	// takeoverExt names the file held while a stale claim is removed (clearStale).
	takeoverExt = ".takeover"
)

// askEvery is how often a running Tray asks for a newer release (D29); how often GitHub is
// really asked is update.Latest's rule. Tests shorten it.
var askEvery = time.Hour

// runForeground is `tray --foreground`: the Tray itself, in this process, until it is stopped,
// quit, or the user logs out.
func (t *Tray) runForeground(ctx context.Context, env cli.Env) error {
	dirs := env.Dirs
	if dirs.State == "" {
		return &cli.Error{Code: CodeUnavailable, Exit: 1, Message: host.ErrUnavailable.Error() + " (there is no state folder)"}
	}
	if Running(dirs) {
		return nil // a second Tray exits at once (INV-01)
	}
	release, ok := begin(dirs)
	if !ok {
		return nil // another Tray is starting this moment, or has just started (EC-01)
	}
	self, err := procOf(os.Getpid())
	if err != nil {
		self = platform.Proc{PID: os.Getpid(), Start: now().UTC().Truncate(time.Millisecond)}
	}
	version := env.Build.Version
	if version == "" {
		version = "dev"
	}
	if err := writeInstance(dirs, self, version); err != nil {
		release()
		return &cli.Error{Code: CodeUnavailable, Exit: 1, Message: host.ErrUnavailable.Error() + " (" + err.Error() + ")"}
	}
	release()
	defer removeInstance(dirs, self)
	if t.deps.GOOS == "windows" {
		if exe, err := t.deps.Exe(); err == nil {
			registryRun{key: runKey}.repair(exe)
		}
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s := newState(t, env, cancel)
	h := t.deps.Host()
	s.host = h // before the first poll: the answer about a newer release shows through it (D29)
	s.poll()

	var loops sync.WaitGroup
	defer loops.Wait()
	defer cancel()
	loops.Go(func() {
		tick := time.NewTicker(pollEvery)
		defer tick.Stop()
		beats := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			if stopAsked(dirs) {
				cancel()
				return
			}
			if beats++; beats%int(heartbeat/pollEvery) == 0 {
				_ = writeInstance(dirs, self, version)
			}
			if s.poll() {
				h.Show(s.look())
			}
		}
	})

	activated := make(chan func(), 1) // stops the notification activator, once it is served
	err = h.Run(ctx, s.look(), host.Events{Clicked: s.click, Opening: func() {
		s.refreshAgents(false)
		s.poll()
		h.Show(s.look())
	}}, func() {
		logRecord(env, cmdTray, "", "started", "")
		s.refreshAgents(true)
		loops.Go(s.updateVSCode)
		if n, ok := h.(host.Notifier); ok {
			_ = n.ServeNotifications(func(key string) { s.goTo(key) })
		}
		// A click on a Windows notification comes straight here (D24); where the activator
		// can't be served, Windows starts go for it instead.
		if stop, err := s.t.deps.Activate(func(args string) {
			if key, ok := ParseTarget(args); ok {
				s.goTo(key)
			}
		}); err == nil {
			activated <- stop
		}
	})
	select {
	case stop := <-activated:
		stop()
	default:
	}
	var unavailable *host.Unavailable
	if errors.As(err, &unavailable) {
		logRecord(env, cmdTray, "", "failed", CodeUnavailable)
		e := &cli.Error{Code: CodeUnavailable, Exit: 1, Message: unavailable.Error()}
		if unavailable.Hint != "" {
			_, _ = fmt.Fprintln(env.Stderr, env.ErrStyle().Error("agentbell: "+e.Error()))
			_, _ = fmt.Fprintln(env.Stderr, env.ErrStyle().Dim(unavailable.Hint))
			return cli.ExitCode(1)
		}
		return e
	}
	if err != nil {
		logRecord(env, cmdTray, "", "failed", CodeUnavailable)
		return &cli.Error{Code: CodeUnavailable, Exit: 1, Message: host.ErrUnavailable.Error() + " (" + err.Error() + ")"}
	}
	logRecord(env, cmdTray, "", "stopped", "")
	return nil
}

// begin takes the claim to start a Tray, and with the claim held looks once more for a running
// one. runForeground looks before it asks for the claim, and between that look and the claim
// another Tray can take the claim, write tray.json and give the claim back: without the second
// look both would run (EC-01). Whoever holds the claim is the only one deciding, so this look
// can't be overtaken.
func begin(dirs platform.Dirs) (release func(), ok bool) {
	release, ok = claim(dirs)
	if !ok {
		return nil, false
	}
	if Running(dirs) {
		release()
		return nil, false
	}
	return release, true
}

// claim makes the file that says a Tray is starting; false when another holds a fresh one. The
// release removes it.
func claim(dirs platform.Dirs) (release func(), ok bool) {
	dir := dirOf(dirs)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return func() {}, true // no claim possible: tray.json still decides
	}
	path := filepath.Join(dir, claimFile)
	for range 2 {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = f.Close()
			return func() { _ = os.Remove(path) }, true
		}
		if !errors.Is(err, fs.ErrExist) {
			return func() {}, true
		}
		info, err := os.Stat(path)
		if err != nil || time.Since(info.ModTime()) < claimStale {
			return nil, false
		}
		if !clearStale(path) {
			return nil, false
		}
	}
	return nil, false
}

// clearStale removes a claim left by a Tray that died starting; false when another Tray is doing
// so, or has made a fresh claim since. One Tray at a time does it, behind a file of its own:
// without it two Trays that both saw the old claim could each remove it, the second removing
// the first's fresh one, and both would start.
func clearStale(path string) bool {
	lock := path + takeoverExt
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		if info, err := os.Stat(lock); err == nil && time.Since(info.ModTime()) >= claimStale {
			_ = os.Remove(lock) // left by a Tray that died right here: the next start gets through
		}
		return false
	}
	if err == nil {
		_ = f.Close()
		defer func() { _ = os.Remove(lock) }()
	}
	info, err := os.Stat(path)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist) // removed since: the claim is free
	}
	if time.Since(info.ModTime()) < claimStale {
		return false // claimed again since the first look
	}
	return os.Remove(path) == nil
}

// state is what the running Tray knows: the Sessions as last read, and what the menu shows.
type state struct {
	t    *Tray
	env  cli.Env
	quit func()
	host host.Host
	ctx  context.Context

	mu       sync.Mutex
	files    map[string]fileStamp // the Session files as last listed, by key
	sessions map[string]alert.Session
	mute     alert.Mute
	config   config.Config
	confAt   fileStamp
	view     View
	flash    map[string]time.Time // rows showing "(can't bring forward)" until then
	errText  string               // the menu header's message, its mark first: an error, or how an action went
	errUntil time.Time
	// Settings › Agents (D17): the Agents as `status` last listed them, when, and whether a read
	// is under way.
	agents      []agentRow
	agentsKnown bool
	agentsAt    time.Time
	agentsBusy  bool
	ids         map[string]int // stable menu ids, by action name
	actions     map[int]func()
	shown       string // what the host shows, to tell a change
	autostart   bool
	// The Update notice (D29): the newer release as last answered, when it was last asked for,
	// and whether an answer is awaited.
	newer   string
	askedAt time.Time
	asking  bool
}

// fileStamp tells a file's change: its size and modification time.
type fileStamp struct {
	size int64
	mod  time.Time
}

func newState(t *Tray, env cli.Env, quit func()) *state {
	return &state{
		t: t, env: env, quit: quit, ctx: context.Background(),
		files: map[string]fileStamp{}, sessions: map[string]alert.Session{},
		flash: map[string]time.Time{}, ids: map[string]int{}, actions: map[int]func(){},
		config: env.Config,
	}
}

// poll reads what changed (D4), drops the Sessions that ended (D6), and reports whether the
// look changed.
func (s *state) poll() bool {
	dirs := s.env.Dirs
	nowAt := s.env.Now()
	dir := filepath.Join(dirs.State, "sessions")
	entries, _ := os.ReadDir(dir)

	s.mu.Lock()
	defer s.mu.Unlock()
	seen := map[string]bool{}
	for _, e := range entries {
		key, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !alert.IsSessionKey(key) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		seen[key] = true
		stamp := fileStamp{info.Size(), info.ModTime()}
		if old, ok := s.files[key]; ok && old == stamp {
			continue
		}
		s.files[key] = stamp
		if session, ok := alert.ReadSession(dirs, key); ok {
			s.sessions[key] = session
		} else {
			delete(s.sessions, key) // unreadable or of another schemaVersion: skipped, kept (EC-06)
		}
	}
	for key := range s.files {
		if !seen[key] {
			delete(s.files, key)
			delete(s.sessions, key)
		}
	}
	// D6: the Sessions that ended.
	for key, session := range s.sessions {
		if ended(session, nowAt) {
			_ = alert.RemoveSession(dirs, key)
			delete(s.sessions, key)
			delete(s.files, key)
		}
	}
	s.mute = alert.ReadMute(dirs, nowAt)
	if info, err := os.Stat(dirs.ConfigFile); err == nil {
		if stamp := (fileStamp{info.Size(), info.ModTime()}); stamp != s.confAt {
			s.confAt = stamp
			s.config, _ = config.Load(dirs.ConfigFile)
		}
	}
	s.autostart = autostartFor(s.t.deps.GOOS, s.env).exists()
	s.askLatest(nowAt)

	list := make([]alert.Session, 0, len(s.sessions))
	for _, session := range s.sessions {
		list = append(list, session)
	}
	s.view = BuildView(list, s.mute, nowAt, s.t.deps.GOOS)
	s.vscodeHints(&s.view, list)
	sig := s.signature(nowAt)
	changed := sig != s.shown
	s.shown = sig
	return changed
}

// ended reports whether the Card drops s now (D6): Done and Error 30 min after their Event;
// Running and Waiting when the Agent process is gone, or 12 h after their last Event.
func ended(s alert.Session, at time.Time) bool {
	age := at.Sub(s.Updated)
	switch s.Event {
	case alert.EventDone, alert.EventError:
		return age >= doneFor
	}
	if age >= activeFor {
		return true
	}
	agent := s.Focus.Agent
	return agent.PID > 0 && !agent.Start.IsZero() && !alive(agent)
}

// signature is what the host shows, as text, to tell a change.
func (s *state) signature(at time.Time) string {
	var b strings.Builder
	v := s.view
	fmt.Fprintf(&b, "%s|%t|%s|%s|%v|%t|", v.Icon, v.Muted, v.Badge, v.Tooltip, v.More, s.autostart)
	for _, rows := range [][]Row{v.Running, v.Waiting, v.Done} {
		for _, r := range rows {
			fmt.Fprintf(&b, "%s/%s/%s;", r.Key, r.label(), s.flashOf(r.Key, at))
		}
	}
	if at.Before(s.errUntil) {
		b.WriteString(s.errText)
	}
	fmt.Fprintf(&b, "|%v|%v|%v|%t%v", s.config.Sound, s.config.DesktopNotification, s.config.Tray, s.agentsKnown, s.agents)
	// The two Phone alerts settings the menu shows (D26); the Channel name is no part of it.
	fmt.Fprintf(&b, "|%t|%t|", s.config.Phone.Enabled, s.config.Phone.Events.Done)
	fmt.Fprintf(&b, "%s|%t|", s.newer, s.config.Update.Check)
	for _, p := range s.config.Projects {
		fmt.Fprintf(&b, "%s=%s;", p.Folder, p.Sound)
	}
	for _, p := range s.mute.Projects {
		fmt.Fprintf(&b, "%s<%s;", p.Place, p.Until)
	}
	return b.String()
}

func (s *state) flashOf(key string, at time.Time) string {
	if at.Before(s.flash[key]) {
		return "(can't bring forward)"
	}
	return ""
}

// look is what the host shows now.
func (s *state) look() host.Look {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.view
	st, muted, badge := string(v.Icon), v.Muted, v.Badge
	title := ""
	if s.t.deps.GOOS == "darwin" {
		title, badge = v.Badge, "" // on macOS the waiting count is the title (D12)
	}
	look := host.Look{
		Icon: func(size int) *image.NRGBA {
			return icon.Image(st, muted, min(max(size, 8), 256), badge) // drawn in the size asked for
		},
		Glyph: func(size int, light bool) *image.NRGBA {
			return icon.Glyph(st, muted, light, min(max(size, 8), 256))
		},
		Title:   title,
		Tooltip: v.Tooltip,
		Menu:    s.menu(s.env.Now()),
	}
	// The counts of the Windows taskbar strip (D16): running, waiting, done (errors with done);
	// none while tray.taskbarCounts is off (D19).
	if !s.config.Tray.TaskbarCounts {
		return look
	}
	look.Counts = []host.Count{
		{State: "running", N: len(v.Running) + v.More[0]},
		{State: "waiting", N: len(v.Waiting) + v.More[1]},
		{State: "done", N: len(v.Done) + v.More[2]},
	}
	return look
}

// click runs the action of a menu item; the host calls it off its own thread.
func (s *state) click(id int) {
	s.mu.Lock()
	action := s.actions[id]
	s.mu.Unlock()
	if action != nil {
		action()
	}
	s.poll()
	if s.host != nil {
		s.host.Show(s.look())
	}
}

// setError shows message in the menu header, after ✗, for 5 s.
func (s *state) setError(message string) {
	s.mu.Lock()
	s.errText, s.errUntil = "✗ "+message, s.env.Now().Add(flashFor)
	s.mu.Unlock()
}

// setNote shows how an action went in the menu header, after ✓, for 10 s.
func (s *state) setNote(message string) {
	s.mu.Lock()
	s.errText, s.errUntil = "✓ "+message, s.env.Now().Add(2*flashFor)
	s.mu.Unlock()
}

// goTo is Go to for a row or a clicked notification (D7, D9).
func (s *state) goTo(key string) {
	began := time.Now()
	session, ok := alert.ReadSession(s.env.Dirs, key)
	if !ok {
		logRecord(s.env, cmdTray, "", "error", CodeNotFound)
		s.mu.Lock()
		delete(s.sessions, key)
		delete(s.files, key)
		s.mu.Unlock()
		return
	}
	r := s.t.deps.GoTo(s.ctx, s.env, session)
	code := ""
	if r.Level == LevelNone {
		code = CodeGoNone
		s.mu.Lock()
		s.flash[key] = s.env.Now().Add(flashFor)
		s.mu.Unlock()
	}
	logTook(s.env, cmdTray, session.Agent, "go:"+string(r.Level), code, time.Since(began))
}

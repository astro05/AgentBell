// SPDX-License-Identifier: MIT

package tray_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/applog"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/config"
	"github.com/astro05/AgentBell/internal/platform"
	"github.com/astro05/AgentBell/internal/tray"
	"github.com/astro05/AgentBell/internal/tray/host"
	"github.com/astro05/AgentBell/internal/tray/icon"
)

// fakeHost is an OS tray that records what it is shown and clicks on request.
type fakeHost struct {
	mu   sync.Mutex
	look host.Look
	ev   host.Events
	fail error
	runs *atomic.Int32 // how many Trays reached Run, of every fakeHost of the test
}

func (h *fakeHost) Run(ctx context.Context, look host.Look, ev host.Events, ready func()) error {
	if h.fail != nil {
		return h.fail
	}
	h.runs.Add(1)
	h.mu.Lock()
	h.look, h.ev = look, ev
	h.mu.Unlock()
	ready()
	<-ctx.Done()
	return nil
}

func (h *fakeHost) Show(look host.Look) {
	h.mu.Lock()
	h.look = look
	h.mu.Unlock()
}

func (h *fakeHost) current() host.Look {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.look
}

// item finds the menu entry whose labels start with path, level by level.
func (h *fakeHost) item(path ...string) (host.Item, bool) {
	items := h.current().Menu
	var found host.Item
	for _, label := range path {
		i := slices.IndexFunc(items, func(it host.Item) bool { return strings.HasPrefix(it.Label, label) })
		if i < 0 {
			return host.Item{}, false
		}
		found = items[i]
		items = found.Children
	}
	return found, true
}

// click chooses the entry, and waits for its action to end.
func (h *fakeHost) click(t *testing.T, path ...string) {
	t.Helper()
	it, ok := h.item(path...)
	if !ok || it.ID == 0 {
		t.Fatalf("no menu item %q in %v", path, labels(h.current().Menu))
	}
	h.mu.Lock()
	clicked := h.ev.Clicked
	h.mu.Unlock()
	clicked(it.ID)
}

// rows are the labels of the menu's top-level entries that contain part.
func (h *fakeHost) rows(part string) []string {
	var out []string
	for _, it := range h.current().Menu {
		if strings.Contains(it.Label, part) {
			out = append(out, it.Label)
		}
	}
	return out
}

func labels(items []host.Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Label)
	}
	return out
}

// machine is one user of the Tray: a state folder, a config file, a log.
type machine struct {
	home, state, configFile string
	dirs                    platform.Dirs
	runs                    atomic.Int32
	host                    *fakeHost
	goTo                    func(alert.Session) tray.Result
	started                 atomic.Int32
	runFn                   func(argv []string) ([]byte, error) // the programs the Tray runs; nil: none found
	updates                 atomic.Int32
	goos                    string                       // the OS the Tray thinks it runs on; "": this one
	terminal                string                       // the Sessions' terminal; "": Windows Terminal; "-": none
	chain                   []string                     // the executables of the Sessions' chain
	lookPath                func(string) (string, error) // finds programs; nil: none found
	latest                  func() string                // the newer release the Tray is told of; nil: it can't ask
	noticesMu               sync.Mutex
	notices                 [][2]string // the Desktop notifications the Tray showed itself: title, body
	ctx                     context.Context
	activator               fakeActivator
	// windows are the programs other than the Tray it was asked to start; windowErr is what
	// starting one fails with.
	windowsMu sync.Mutex
	windows   [][]string
	windowErr error
}

// startedWindows are the programs, other than the Tray, that the Tray started.
func (m *machine) startedWindows() [][]string {
	m.windowsMu.Lock()
	defer m.windowsMu.Unlock()
	return slices.Clone(m.windows)
}

// fakeActivator stands in for Windows' notification activator: click hands launch arguments to
// whoever serves it.
type fakeActivator struct {
	mu      sync.Mutex
	handler func(string)
	served  int   // how often Serve succeeded
	err     error // what Serve fails with; nil: it succeeds
}

func (a *fakeActivator) serve(h func(string)) (func(), error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err != nil {
		return nil, a.err
	}
	if a.handler != nil {
		return nil, errors.New("already served")
	}
	a.handler, a.served = h, a.served+1
	return func() {
		a.mu.Lock()
		a.handler = nil
		a.mu.Unlock()
	}, nil
}

// click hands args to the activator's server; false when none serves it.
func (a *fakeActivator) click(args string) bool {
	a.mu.Lock()
	h := a.handler
	a.mu.Unlock()
	if h == nil {
		return false
	}
	h(args)
	return true
}

func newMachine(t *testing.T) *machine {
	t.Helper()
	m := &machine{home: t.TempDir(), ctx: t.Context()}
	m.state = filepath.Join(m.home, "state")
	m.configFile = filepath.Join(m.home, "config.json")
	m.dirs = platform.ResolveDirs(runtime.GOOS, m.getenv, m.home)
	m.host = &fakeHost{runs: &m.runs}
	self, err := platform.ProcOf(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	trayJSON := filepath.Join(m.dirs.State, "tray", "tray.json")
	// This test process stands in for the Tray's: it is "alive" while its tray.json is there, and
	// nothing is ever killed.
	t.Cleanup(tray.SetSeams(nil, func(p platform.Proc) bool {
		if p.PID != self.PID {
			return platform.Alive(p)
		}
		if !p.Start.Equal(self.Start) {
			return false
		}
		_, err := os.Stat(trayJSON)
		return err == nil
	}, func(int) error { return errors.New("the test kills nothing") }, nil, nil))
	return m
}

func (m *machine) getenv(name string) string {
	switch name {
	case "XDG_STATE_HOME", "LOCALAPPDATA":
		return m.state
	case "XDG_CONFIG_HOME", "APPDATA":
		return filepath.Join(m.home, "config")
	case "AGENTBELL_CONFIG":
		return m.configFile
	case "HOME", "USERPROFILE":
		return m.home
	case "VSCODE_EXTENSIONS":
		return filepath.Join(m.home, "vscode-extensions")
	}
	return ""
}

// shownNotices is the Desktop notifications the Tray showed itself, so far.
func (m *machine) shownNotices() [][2]string {
	m.noticesMu.Lock()
	defer m.noticesMu.Unlock()
	return slices.Clone(m.notices)
}

func (m *machine) newTray() *tray.Tray {
	var latest func(context.Context, cli.Env) string
	if m.latest != nil {
		latest = func(context.Context, cli.Env) string { return m.latest() }
	}
	return tray.New(tray.Deps{
		Latest: latest,
		Notify: func(_ context.Context, _ cli.Env, title, body string) {
			m.noticesMu.Lock()
			defer m.noticesMu.Unlock()
			m.notices = append(m.notices, [2]string{title, body})
		},
		Host: func() host.Host { return m.host },
		GoTo: func(_ context.Context, _ cli.Env, s alert.Session) tray.Result {
			if m.goTo != nil {
				return m.goTo(s)
			}
			return tray.Result{Level: tray.LevelPane, Method: "fake"}
		},
		Start: func(argv []string) error {
			if len(argv) > 1 && argv[1] != "tray" {
				m.windowsMu.Lock()
				defer m.windowsMu.Unlock()
				if m.windowErr != nil {
					return m.windowErr
				}
				m.windows = append(m.windows, argv)
				return nil
			}
			m.started.Add(1)
			go m.run(m.ctx, "tray", "--foreground")
			return nil
		},
		Exe:  func() (string, error) { return filepath.Join(m.home, "bin", "agentbell"), nil },
		GOOS: cmp.Or(m.goos, runtime.GOOS),
		Run: func(_ context.Context, argv []string) ([]byte, error) {
			if m.runFn == nil {
				return nil, errors.New("no such program")
			}
			return m.runFn(argv)
		},
		Update: func(cli.Env, string) error { m.updates.Add(1); return nil },
		LookPath: func(name string) (string, error) {
			if m.lookPath == nil {
				return "", errors.New("not found")
			}
			return m.lookPath(name)
		},
		Activate: m.activator.serve,
	})
}

type ran struct {
	exit           int
	stdout, stderr string
}

func (m *machine) run(ctx context.Context, args ...string) ran {
	var stdout, stderr bytes.Buffer
	exit := cli.Run(ctx, m.newTray().Commands(), args, cli.Env{
		Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr, Getenv: m.getenv,
		Console: func(io.Writer) (int, bool) { return 0, false },
	})
	return ran{exit, stdout.String(), stderr.String()}
}

// foreground runs a Tray until the test ends, and waits for it to show.
func (m *machine) foreground(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(m.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.run(ctx, "tray", "--foreground")
	}()
	t.Cleanup(func() { cancel(); <-done })
	m.waitFor(t, "the Tray to run", func() bool { return tray.Running(m.dirs) && m.host.current().Menu != nil })
}

func (m *machine) waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("waited 3 s for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (m *machine) log() string {
	b, _ := os.ReadFile(filepath.Join(m.dirs.State, "agentbell.log"))
	return string(b)
}

// writeSession writes a Session file as alert does (SPEC-Alert-001 §3.3).
func (m *machine) writeSession(t *testing.T, key string, event alert.Event, updated time.Time, agentPID int, version int) {
	t.Helper()
	ts := updated.UTC().Format("2006-01-02T15:04:05.000Z07:00")
	focus := map[string]any{"tty": "", "ids": map[string]string{}}
	if agentPID > 0 {
		focus["agent"] = map[string]any{"pid": agentPID, "start": ts, "exe": "node"}
	}
	var chain []map[string]any
	for i, exe := range m.chain {
		chain = append(chain, map[string]any{"pid": 9000 + i, "start": ts, "exe": exe})
	}
	if chain != nil {
		focus["chain"] = chain
	}
	terminal := cmp.Or(m.terminal, "Windows Terminal")
	if terminal == "-" {
		terminal = ""
	}
	b, _ := json.Marshal(map[string]any{
		"schemaVersion": version, "key": key, "agent": "claude-code", "agentName": "Claude Code", "event": event,
		"since": ts, "updated": ts, "project": "api", "place": "3fa9c2e1", "terminal": terminal,
		"folder": filepath.Join(m.home, "api"), "focus": focus,
	})
	dir := filepath.Join(m.dirs.State, "sessions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, key+".json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (m *machine) sessionExists(key string) bool {
	_, err := os.Stat(filepath.Join(m.dirs.State, "sessions", key+".json"))
	return err == nil
}

func TestTrayInstance(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-01 one Tray, however often and however fast it is started", func(t *testing.T) {
		m := newMachine(t)
		ctx, cancel := context.WithCancel(t.Context())
		m.ctx = ctx
		defer func() {
			cancel()
			time.Sleep(100 * time.Millisecond)
		}()
		first := m.run(t.Context(), "tray")
		second := m.run(t.Context(), "tray")
		if first.exit != 0 || first.stdout != "✓ The AgentBell tray is running.\n" {
			t.Errorf("first tray: %d %q %q", first.exit, first.stdout, first.stderr)
		}
		if second.exit != 0 || second.stdout != "ℹ The AgentBell tray is already running.\n" {
			t.Errorf("second tray: %d %q %q", second.exit, second.stdout, second.stderr)
		}
		// Two Trays starting at the same moment.
		var both sync.WaitGroup
		for range 2 {
			both.Go(func() { m.run(ctx, "tray", "--foreground") })
		}
		both.Wait() // each returns at once: one is running already
		if got := m.runs.Load(); got != 1 {
			t.Errorf("%d Trays ran; want 1 (INV-01)", got)
		}
		b, err := os.ReadFile(filepath.Join(m.dirs.State, "tray", "tray.json"))
		var f struct {
			PID              int
			Start, Heartbeat string
		}
		if err != nil || json.Unmarshal(b, &f) != nil || f.PID != os.Getpid() || f.Start == "" {
			t.Fatalf("tray.json = %s, %v", b, err)
		}
		beat, _ := time.Parse(time.RFC3339Nano, f.Heartbeat)
		if age := time.Since(beat); age > 5*time.Second {
			t.Errorf("heartbeat %v old", age)
		}
	})

	t.Run("SPEC-Tray-001-AC-01 two `tray` at the same moment start one Tray", func(t *testing.T) {
		m := newMachine(t)
		ctx, cancel := context.WithCancel(t.Context())
		m.ctx = ctx
		defer func() {
			cancel()
			time.Sleep(100 * time.Millisecond)
		}()
		var both sync.WaitGroup
		var outs [2]ran
		for i := range 2 {
			both.Go(func() { outs[i] = m.run(t.Context(), "tray") })
		}
		both.Wait()
		for _, r := range outs {
			if r.exit != 0 || !strings.Contains(r.stdout, "running") {
				t.Errorf("tray: %d %q %q", r.exit, r.stdout, r.stderr)
			}
		}
		time.Sleep(200 * time.Millisecond)
		if got := m.runs.Load(); got != 1 {
			t.Errorf("%d Trays ran; want 1 (EC-01)", got)
		}
	})

	t.Run("SPEC-Tray-001-AC-01 a `tray` that looked before another had started, and gets the claim after it, starts no second Tray", func(t *testing.T) {
		// The order that let two through (CI run 51098277672, Windows): B looks for a Tray and finds
		// none; A takes the claim, writes tray.json and gives the claim back; B takes the claim.
		// This is B at that point: no claim held by anyone, and A's tray.json there.
		m := newMachine(t)
		self, err := platform.ProcOf(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(m.dirs.State, "tray")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(map[string]any{"schemaVersion": 1, "pid": self.PID,
			"start": self.Start.UTC().Format(time.RFC3339Nano), "heartbeat": time.Now().UTC().Format(time.RFC3339Nano), "version": "a"})
		if err := os.WriteFile(filepath.Join(dir, "tray.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		if !tray.Running(m.dirs) {
			t.Fatal("the fixture's tray.json doesn't count as a running Tray")
		}
		release, ok := tray.Begin(m.dirs)
		if ok {
			release()
			t.Error("the claim was given while a Tray runs; want none, so that no second Tray starts (EC-01)")
		}
		if _, err := os.Stat(filepath.Join(dir, "starting")); err == nil {
			t.Error("the claim file is left behind")
		}
	})

	t.Run("SPEC-Tray-001-AC-01 a claim left by a Tray that died starting is removed by one `tray` at a time", func(t *testing.T) {
		// Two that both saw the old claim could each remove it, the second removing the first's
		// fresh one. The file `starting.takeover` is held for the removal.
		m := newMachine(t)
		dir := filepath.Join(m.dirs.State, "tray")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		claim, lock := filepath.Join(dir, "starting"), filepath.Join(dir, "starting.takeover")
		old := time.Now().Add(-time.Minute)
		stale := func(path string) {
			t.Helper()
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
		}

		// Another `tray` is removing the old claim this moment: this one starts nothing and
		// leaves both files.
		stale(claim)
		if err := os.WriteFile(lock, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if release, ok := tray.Begin(m.dirs); ok {
			release()
			t.Fatal("the claim was given while another `tray` was removing the old one")
		}
		for _, path := range []string{claim, lock} {
			if _, err := os.Stat(path); err != nil {
				t.Errorf("%s: %v; want it left to the `tray` that holds it", filepath.Base(path), err)
			}
		}

		// That `tray` died there: the next start clears its file, the one after gets the claim.
		stale(lock)
		if release, ok := tray.Begin(m.dirs); ok {
			release()
			t.Fatal("the claim was given in the same start that found the removal abandoned")
		}
		if _, err := os.Stat(lock); err == nil {
			t.Fatal("the abandoned starting.takeover is still there")
		}
		release, ok := tray.Begin(m.dirs)
		if !ok {
			t.Fatal("no claim after the abandoned removal was cleared; want the old claim taken over")
		}
		if info, err := os.Stat(claim); err != nil || time.Since(info.ModTime()) > 10*time.Second {
			t.Errorf("the claim file: %v, %v; want a fresh one", info, err)
		}
		release()
		for _, path := range []string{claim, lock} {
			if _, err := os.Stat(path); err == nil {
				t.Errorf("%s is left behind", filepath.Base(path))
			}
		}
	})

	t.Run("SPEC-Tray-001-AC-02 a stale or foreign tray.json doesn't count; --stop stops the Tray", func(t *testing.T) {
		self, _ := platform.ProcOf(os.Getpid())
		for _, tc := range []struct {
			name  string
			start time.Time
			beat  time.Duration
		}{
			{"a heartbeat 10 s old", self.Start, -10 * time.Second},
			{"the pid with another start time", self.Start.Add(-time.Hour), 0},
		} {
			m := newMachine(t)
			ctx, cancel := context.WithCancel(t.Context())
			m.ctx = ctx
			dir := filepath.Join(m.dirs.State, "tray")
			_ = os.MkdirAll(dir, 0o700)
			b, _ := json.Marshal(map[string]any{"schemaVersion": 1, "pid": os.Getpid(),
				"start": tc.start.UTC().Format(time.RFC3339Nano), "heartbeat": time.Now().Add(tc.beat).UTC().Format(time.RFC3339Nano), "version": "old"})
			_ = os.WriteFile(filepath.Join(dir, "tray.json"), b, 0o600)
			if r := m.run(t.Context(), "tray"); r.exit != 0 || !strings.HasPrefix(r.stdout, "✓") || m.started.Load() != 1 {
				t.Errorf("%s: tray %d %q, %d started; want a new Tray (EC-02, EC-03)", tc.name, r.exit, r.stdout, m.started.Load())
			}
			start := time.Now()
			if r := m.run(t.Context(), "tray", "--stop"); r.exit != 0 || r.stdout != "✓ The AgentBell tray stopped.\n" {
				t.Errorf("%s: --stop %d %q %q", tc.name, r.exit, r.stdout, r.stderr)
			}
			if took := time.Since(start); took > 3*time.Second {
				t.Errorf("--stop took %v", took)
			}
			for _, name := range []string{"tray.json", "stop"} {
				if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
					t.Errorf("%s left after --stop", name)
				}
			}
			if r := m.run(t.Context(), "tray", "--stop"); r.exit != 0 || r.stdout != "ℹ The AgentBell tray isn't running.\n" {
				t.Errorf("--stop again: %d %q (EC-13)", r.exit, r.stdout)
			}
			cancel()
		}
	})

	t.Run("SPEC-Tray-001-AC-02 a Tray that doesn't stop is E_TRAY_STOP", func(t *testing.T) {
		m := newMachine(t)
		self, _ := platform.ProcOf(os.Getpid())
		dir := filepath.Join(m.dirs.State, "tray")
		_ = os.MkdirAll(dir, 0o700)
		// A tray.json kept fresh by nobody who reads the stop file.
		write := func() {
			b, _ := json.Marshal(map[string]any{"schemaVersion": 1, "pid": os.Getpid(),
				"start": self.Start.UTC().Format(time.RFC3339Nano), "heartbeat": time.Now().UTC().Format(time.RFC3339Nano)})
			_ = os.WriteFile(filepath.Join(dir, "tray.json"), b, 0o600)
		}
		write()
		r := m.run(t.Context(), "tray", "--stop")
		if r.exit != 1 || !strings.Contains(r.stderr, "(E_TRAY_STOP)") || !strings.Contains(r.stderr, fmt.Sprint(os.Getpid())) {
			t.Errorf("--stop of a Tray that won't stop: %d %q", r.exit, r.stderr)
		}
	})
}

func TestTrayCard(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-07 a new Event shows within 2 s", func(t *testing.T) {
		m := newMachine(t)
		m.foreground(t)
		c, _ := config.Load("")
		c.Events.Waiting = false // the Session is written, no Alert is given
		env := cli.Env{Dirs: m.dirs, Config: c, Getenv: m.getenv, Now: time.Now, Log: applog.Open(m.dirs.State)}
		a := alert.New(alert.Deps{Players: func(cli.Env) []alert.Player { return nil }})
		r := alert.Request{Agent: "claude-code", Session: "s1", Event: alert.EventRunning}
		a.Dispatch(t.Context(), env, r)
		m.waitFor(t, "running", func() bool { return strings.Contains(m.host.current().Tooltip, "1 running") })
		r.Event = alert.EventWaiting
		a.Dispatch(t.Context(), env, r)
		start := time.Now()
		m.waitFor(t, "waiting", func() bool { return m.host.current().Tooltip == "AgentBell · 0 running · 1 waiting" })
		if took := time.Since(start); took > 2*time.Second {
			t.Errorf("the change took %v", took)
		}
		size := 32
		if runtime.GOOS == "darwin" {
			if got := m.host.current().Title; got != "1" {
				t.Errorf("title %q; want 1", got)
			}
			return
		}
		got := m.host.current().Icon(size)
		want := icon.Image("waiting", false, size, "1")
		if !bytes.Equal(got.Pix, want.Pix) {
			t.Error("the icon isn't the amber one with badge 1")
		}
	})

	t.Run("SPEC-Tray-001-AC-08 ended Sessions are dropped, bad files skipped, Clear done", func(t *testing.T) {
		m := newMachine(t)
		now := time.Now()
		m.writeSession(t, keyOf(1), alert.EventDone, now.Add(-10*time.Minute), 0, 1)
		m.writeSession(t, keyOf(2), alert.EventDone, now.Add(-40*time.Minute), 0, 1)
		m.writeSession(t, keyOf(3), alert.EventRunning, now.Add(-time.Minute), 999999, 1)
		m.writeSession(t, keyOf(4), alert.EventWaiting, now.Add(-13*time.Hour), 0, 1)
		m.writeSession(t, keyOf(5), alert.EventWaiting, now, 0, 2)
		_ = os.WriteFile(filepath.Join(m.dirs.State, "sessions", keyOf(6)+".json"), []byte("{broken"), 0o600)
		m.foreground(t)
		for key, want := range map[string]bool{keyOf(1): true, keyOf(2): false, keyOf(3): false, keyOf(4): false, keyOf(5): true, keyOf(6): true} {
			if got := m.sessionExists(key); got != want {
				t.Errorf("after the poll, %s exists %v; want %v", key, got, want)
			}
		}
		if done := m.host.rows("— done"); len(done) != 1 {
			t.Errorf("done rows %v; want the 10-min one only", done)
		}
		m.host.click(t, "Clear done")
		if m.sessionExists(keyOf(1)) {
			t.Error("Clear done left the 10-min done file")
		}
	})

	t.Run("SPEC-Tray-001-AC-26 the menu is compact: a summary, the rows with their dots, then Mute, Projects, Settings and Quit", func(t *testing.T) {
		m := newMachine(t)
		m.foreground(t)
		want := []string{"AgentBell · no agents running", "", "No agents", "", "Mute", "Settings", "", "Quit"}
		if got := labels(m.host.current().Menu); !slices.Equal(got, want) {
			t.Errorf("with no Session the menu is %q; want %q", got, want)
		}
		now := time.Now()
		m.writeSession(t, keyOf(1), alert.EventDone, now.Add(-time.Minute), 0, 1)
		m.writeSession(t, keyOf(2), alert.EventRunning, now.Add(-2*time.Minute), 0, 1)
		m.writeSession(t, keyOf(3), alert.EventWaiting, now.Add(-3*time.Minute), 0, 1)
		m.writeSession(t, keyOf(4), alert.EventError, now.Add(-30*time.Second), 0, 1)
		m.waitFor(t, "four rows", func() bool { return len(m.host.rows("Claude Code")) == 4 })
		menu := m.host.current().Menu
		var states []string
		for _, it := range menu {
			if !strings.HasPrefix(it.Label, "Claude Code") && !strings.HasPrefix(it.Label, "✗ Claude Code") {
				continue
			}
			if it.Image == nil {
				t.Fatalf("row %q has no dot", it.Label)
			}
			c := it.Image(16).NRGBAAt(8, 8)
			states = append(states, fmt.Sprintf("%02X%02X%02X", c.R, c.G, c.B))
		}
		if want := []string{"F5A623", "2DA44E", "D93025", "8A8A8A"}; !slices.Equal(states, want) {
			t.Errorf("row dots %v; want waiting, running, error, done: %v", states, want)
		}
		if menu[0].Label != "AgentBell · 1 running · 1 waiting" {
			t.Errorf("header %q", menu[0].Label)
		}
		for _, it := range menu {
			for _, gone := range []string{"Running (", "Waiting (", "Done (", "Mute 30 min", "Sound", "Run doctor"} {
				if strings.HasPrefix(it.Label, gone) {
					t.Errorf("top-level entry %q; want it in a submenu or gone", it.Label)
				}
			}
		}
		if _, ok := m.host.item("Clear done"); !ok {
			t.Error("no Clear done with Done rows")
		}
		for _, path := range [][]string{{"Mute", "30 minutes"}, {"Mute", "1 hour"}, {"Mute", "Until tomorrow"}, {"Mute", "Unmute"},
			{"Settings", "Sound"}, {"Settings", "Default Sound", "chime"}, {"Settings", "Desktop notifications"},
			{"Settings", "Start with login"}, {"Settings", "Run doctor"}} {
			if _, ok := m.host.item(path...); !ok {
				t.Errorf("no menu item %q", path)
			}
		}
	})

	t.Run("SPEC-Tray-001-AC-28 the look has the running, waiting and done counts, and the bell for the taskbar", func(t *testing.T) {
		m := newMachine(t)
		now := time.Now()
		for i := 1; i <= 25; i++ {
			m.writeSession(t, keyOf(i), alert.EventWaiting, now.Add(-time.Duration(i)*time.Second), 0, 1)
		}
		m.writeSession(t, keyOf(30), alert.EventRunning, now, 0, 1)
		m.writeSession(t, keyOf(31), alert.EventDone, now, 0, 1)
		m.writeSession(t, keyOf(32), alert.EventError, now, 0, 1)
		m.foreground(t)
		want := []host.Count{{State: "running", N: 1}, {State: "waiting", N: 25}, {State: "done", N: 2}}
		m.waitFor(t, "the counts", func() bool { return slices.Equal(m.host.current().Counts, want) })
		look := m.host.current()
		if look.Glyph == nil {
			t.Fatal("no Glyph")
		}
		if img := look.Glyph(24, true); img.Bounds().Dx() != 24 {
			t.Errorf("Glyph(24) is %v", img.Bounds())
		}
	})

	t.Run("SPEC-Tray-001-AC-29 Settings lists the Agents, connects the missing ones and updates AgentBell", func(t *testing.T) {
		m := newMachine(t)
		exe := filepath.Join(m.home, "bin", "agentbell")
		var mu sync.Mutex
		var setups [][]string
		connected := false
		m.runFn = func(argv []string) ([]byte, error) {
			mu.Lock()
			defer mu.Unlock()
			switch argv[1] {
			case "status":
				hook := "absent"
				if connected {
					hook = "installed"
				}
				return []byte(`{"schemaVersion":1,"agents":[
					{"id":"claude-code","name":"Claude Code","supported":true,"installed":true,"hook":"installed","problem":""},
					{"id":"codex","name":"Codex CLI","supported":true,"installed":true,"hook":"` + hook + `","problem":""},
					{"id":"gemini-cli","name":"Gemini CLI","supported":true,"installed":true,"hook":"outdated","problem":""},
					{"id":"qwen-code","name":"Qwen Code","supported":true,"installed":false,"hook":"absent","problem":""},
					{"id":"kiro","name":"Kiro","supported":true,"installed":true,"hook":"absent","problem":"E_SETTINGS_PARSE"},
					{"id":"zed","name":"Zed","supported":false,"installed":true,"hook":"absent","problem":""}]}`), nil
			case "setup":
				setups = append(setups, argv)
				connected = true
				return []byte(`{"schemaVersion":1,"dryRun":false,"agents":[
					{"id":"codex","result":"installed","code":"","changes":[],"notes":[]},
					{"id":"gemini-cli","result":"updated","code":"","changes":[],"notes":["Restart Gemini CLI to load the hook"]}]}`), nil
			}
			return nil, errors.New("unexpected " + argv[1])
		}
		m.foreground(t)
		m.waitFor(t, "the Agents", func() bool {
			it, ok := m.host.item("Settings", "Agents · 1 connected, 2 to connect")
			return ok && len(it.Children) > 0
		})
		agents, _ := m.host.item("Settings", "Agents")
		var got []string
		for _, it := range agents.Children {
			got = append(got, fmt.Sprintf("%s|%t|%t", it.Label, it.Checked, it.Disabled))
		}
		want := []string{"Claude Code|true|false", "Codex CLI — connect|false|false", "Gemini CLI — update its hook|false|false",
			"Kiro — can't read its settings|false|true", "|false|false", "Connect all (2)|false|false"}
		if !slices.Equal(got, want) {
			t.Fatalf("Agents %q; want %q", got, want)
		}
		m.host.click(t, "Settings", "Agents", "Connect all (2)")
		mu.Lock()
		if len(setups) != 1 || !slices.Equal(setups[0], []string{exe, "setup", "--agents", "codex,gemini-cli", "--yes", "--json"}) {
			t.Errorf("setup ran %q", setups)
		}
		mu.Unlock()
		if it, ok := m.host.item("✓ "); !ok || it.Label != "✓ Connected Codex CLI, Gemini CLI. Restart Gemini CLI to load the hook" {
			t.Errorf("header %q; want what was connected and what to restart", it.Label)
		}
		m.waitFor(t, "the Agents read again", func() bool {
			_, ok := m.host.item("Settings", "Agents · 2 connected, 1 to connect")
			return ok
		})
		m.host.click(t, "Settings", "Update AgentBell…")
		if m.updates.Load() != 1 {
			t.Error("Update AgentBell didn't start the update")
		}
	})

	t.Run("SPEC-Tray-001-AC-32 Settings › Counts on taskbar turns the taskbar strip off and on, on Windows only", func(t *testing.T) {
		m := newMachine(t)
		m.goos = "windows"
		m.writeSession(t, keyOf(1), alert.EventWaiting, time.Now(), 0, 1)
		m.foreground(t)
		m.waitFor(t, "the counts", func() bool { return len(m.host.current().Counts) == 3 })
		if it, ok := m.host.item("Settings", "Counts on taskbar"); !ok || !it.Checkable || !it.Checked {
			t.Fatalf("Settings › Counts on taskbar %+v, %v; want a checked item", it, ok)
		}
		m.host.click(t, "Settings", "Counts on taskbar")
		m.waitFor(t, "the strip to go", func() bool {
			it, _ := m.host.item("Settings", "Counts on taskbar")
			return len(m.host.current().Counts) == 0 && !it.Checked
		})
		if c, _ := config.Load(m.configFile); c.Tray.TaskbarCounts {
			t.Error("the config file still has tray.taskbarCounts true")
		}
		m.host.click(t, "Settings", "Counts on taskbar")
		m.waitFor(t, "the strip to come back", func() bool { return len(m.host.current().Counts) == 3 })

		for _, goos := range []string{"linux", "darwin"} {
			m := newMachine(t)
			m.goos = goos
			m.foreground(t)
			m.waitFor(t, "the menu", func() bool { _, ok := m.host.item("Settings", "Start with login"); return ok })
			if _, ok := m.host.item("Settings", "Counts on taskbar"); ok {
				t.Errorf("%s: Settings has Counts on taskbar; want it on Windows only", goos)
			}
		}
	})

	t.Run("SPEC-Tray-001-AC-33 Default Sound offers every built-in Sound, and a pick is set and played", func(t *testing.T) {
		m := newMachine(t)
		exe := filepath.Join(m.home, "bin", "agentbell")
		played := make(chan []string, 4)
		m.runFn = func(argv []string) ([]byte, error) {
			if argv[1] == "test" {
				played <- argv
			}
			return nil, errors.New("not here")
		}
		m.foreground(t)
		m.waitFor(t, "the menu", func() bool { _, ok := m.host.item("Settings", "Default Sound"); return ok })
		sounds, _ := m.host.item("Settings", "Default Sound")
		var got []string
		for _, it := range sounds.Children {
			got = append(got, fmt.Sprintf("%s|%t", it.Label, it.Checked))
		}
		if want := []string{"chime|true", "bell|false", "ping|false", "blip|false", "trill|false", "knock|false", "wood|false"}; !slices.Equal(got, want) {
			t.Fatalf("Default Sound %q; want %q", got, want)
		}
		m.host.click(t, "Settings", "Default Sound", "trill")
		select {
		case argv := <-played:
			if want := []string{exe, "test", "--sound", "trill", "--no-notification", "--json"}; !slices.Equal(argv, want) {
				t.Errorf("the pick ran %q; want %q", argv, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the pick played nothing")
		}
		if c, _ := config.Load(m.configFile); c.Sound.Default != "trill" {
			t.Errorf("sound.default = %q; want trill", c.Sound.Default)
		}
		m.waitFor(t, "trill checked", func() bool { it, _ := m.host.item("Settings", "Default Sound", "trill"); return it.Checked })
	})

	t.Run("SPEC-Tray-001-AC-09 clicking a row is Go to, logged without the project", func(t *testing.T) {
		m := newMachine(t)
		now := time.Now()
		m.writeSession(t, keyOf(1), alert.EventWaiting, now.Add(-3*time.Minute), 0, 1)
		m.writeSession(t, keyOf(2), alert.EventWaiting, now.Add(-2*time.Minute), 0, 1)
		m.writeSession(t, keyOf(3), alert.EventWaiting, now.Add(-time.Minute), 0, 1)
		var asked []string
		var mu sync.Mutex
		m.goTo = func(s alert.Session) tray.Result {
			mu.Lock()
			asked = append(asked, s.Key)
			mu.Unlock()
			if s.Key == keyOf(2) {
				return tray.Result{Level: tray.LevelNone}
			}
			return tray.Result{Level: tray.LevelWindow, Method: "fake"}
		}
		m.foreground(t)
		rows := func() []host.Item {
			items := m.host.current().Menu
			var out []host.Item
			for _, it := range items {
				if strings.HasPrefix(it.Label, "Claude Code") {
					out = append(out, it)
				}
			}
			return out
		}
		if len(rows()) != 3 {
			t.Fatalf("rows %v", labels(m.host.current().Menu))
		}
		click := func(i int) { m.host.ev.Clicked(rows()[i].ID) }
		click(0)
		click(1)
		if row := rows()[1]; !strings.HasSuffix(row.Label, "(can't bring forward)") {
			t.Errorf("row after go:none %q", row.Label)
		}
		_ = os.Remove(filepath.Join(m.dirs.State, "sessions", keyOf(3)+".json"))
		click(2)
		m.waitFor(t, "the gone row to leave", func() bool { return len(rows()) == 2 })
		if want := []string{keyOf(1), keyOf(2)}; !slices.Equal(asked, want) {
			t.Errorf("Go to asked for %v; want %v", asked, want)
		}
		log := m.log()
		for _, want := range []string{"cmd=tray agent=claude-code event= outcome=go:window code=", "outcome=go:none code=E_GO_NONE", "code=E_SESSION_NOT_FOUND"} {
			if !strings.Contains(log, want) {
				t.Errorf("log has no %q:\n%s", want, log)
			}
		}
		for _, private := range []string{"api", "Windows Terminal", m.home} {
			if strings.Contains(log, private) {
				t.Errorf("the log holds %q (INV-05)", private)
			}
		}
	})

	t.Run("SPEC-Tray-001-AC-10 the Mute items call SetMute and ClearMute", func(t *testing.T) {
		m := newMachine(t)
		type call struct {
			place string
			until time.Time
		}
		var calls []call
		var mu sync.Mutex
		restore := tray.SetSeams(nil, nil, nil, func(_ platform.Dirs, place, _ string, until time.Time) error {
			mu.Lock()
			calls = append(calls, call{place, until})
			mu.Unlock()
			return nil
		}, func(_ platform.Dirs, place string) error {
			mu.Lock()
			calls = append(calls, call{place: "clear:" + place})
			mu.Unlock()
			return nil
		})
		defer restore()
		m.writeSession(t, keyOf(1), alert.EventWaiting, time.Now(), 0, 1)
		m.foreground(t)
		m.host.click(t, "Mute", "30 minutes")
		m.host.click(t, "Mute", "Until tomorrow")
		m.host.click(t, "Projects", "api", "Mute 1 hour")
		mu.Lock()
		got := slices.Clone(calls)
		mu.Unlock()
		if len(got) != 3 || got[0].place != "" || got[1].place != "" || got[2].place != "3fa9c2e1" {
			t.Fatalf("calls %+v", got)
		}
		now := time.Now()
		if d := got[0].until.Sub(now); d < 29*time.Minute || d > 31*time.Minute {
			t.Errorf("Mute 30 min until %v", got[0].until)
		}
		if h, m := got[1].until.Hour(), got[1].until.Minute(); h != 8 || m != 0 || !got[1].until.After(now) {
			t.Errorf("Mute until tomorrow until %v", got[1].until)
		}
		// The muted variant shows while a Mute of everything holds.
		restore()
		if err := alert.SetMute(m.dirs, "", "", time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		m.waitFor(t, "the muted icon", func() bool { return strings.Contains(m.host.current().Tooltip, "muted until") })
		if runtime.GOOS != "darwin" {
			if got, want := m.host.current().Icon(16), icon.Image("waiting", true, 16, "1"); !bytes.Equal(got.Pix, want.Pix) {
				t.Error("the icon isn't the muted variant")
			}
		}
		m.host.click(t, "Mute", "Unmute")
		m.waitFor(t, "unmuted", func() bool { return !strings.Contains(m.host.current().Tooltip, "muted") })
	})

	t.Run("SPEC-Tray-001-AC-11 quick settings change the config file as config set does", func(t *testing.T) {
		m := newMachine(t)
		folder := filepath.Join(m.home, "api")
		if err := os.MkdirAll(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		const text = "{\n  // mine\n  \"version\": 1,\n  \"sound\": { \"default\": \"bell\" }\n}\n"
		if err := os.WriteFile(m.configFile, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		m.writeSession(t, keyOf(1), alert.EventWaiting, time.Now(), 0, 1)
		m.foreground(t)
		m.host.click(t, "Settings", "Sound")
		m.host.click(t, "Settings", "Default Sound", "chime")
		m.host.click(t, "Settings", "Desktop notifications")
		m.host.click(t, "Projects", "api", "Sound", "bell")
		afterSet := readFile(t, m.configFile)
		m.host.click(t, "Projects", "api", "Sound", "Default")
		got := readFile(t, m.configFile)

		want := filepath.Join(t.TempDir(), "config.json")
		_ = os.WriteFile(want, []byte(text), 0o600)
		for _, kv := range [][2]string{{"sound.enabled", "false"}, {"sound.default", "chime"}, {"desktopNotification.enabled", "true"}} {
			if err := config.Set(want, kv[0], kv[1]); err != nil {
				t.Fatal(err)
			}
		}
		if err := config.SetProject(want, folder, "bell"); err != nil {
			t.Fatal(err)
		}
		if w := readFile(t, want); afterSet != w {
			t.Errorf("after the clicks:\n%s\nwant:\n%s", afterSet, w)
		}
		_ = config.UnsetProject(want, folder)
		if w := readFile(t, want); got != w {
			t.Errorf("after Sound ▸ Default:\n%s\nwant:\n%s", got, w)
		}
	})

	t.Run("SPEC-Tray-001-AC-49 Settings › Phone alerts turns them on through the window, off and the finished Event by itself", func(t *testing.T) {
		for _, goos := range []string{"windows", "linux"} {
			m := newMachine(t)
			m.goos = goos
			m.foreground(t)
			settings, _ := m.host.item("Settings")
			after := "Desktop notifications"
			if goos == "windows" {
				after = "Counts on taskbar"
			}
			at := slices.IndexFunc(settings.Children, func(it host.Item) bool { return it.Label == "Phone alerts" })
			if at < 1 || settings.Children[at-1].Label != after {
				t.Fatalf("%s: Settings %v; want Phone alerts after %s", goos, labels(settings.Children), after)
			}
			var got []string
			for _, it := range settings.Children[at].Children {
				got = append(got, fmt.Sprintf("%s|%v|%v", it.Label, it.Checkable, it.Checked))
			}
			if want := []string{"On|true|false", "Also when an agent finishes|true|false", "Channel name…|false|false"}; !slices.Equal(got, want) {
				t.Fatalf("%s: Phone alerts %q; want %q", goos, got, want)
			}
		}

		m := newMachine(t)
		m.foreground(t)
		exe := filepath.Join(m.home, "bin", "agentbell")
		m.host.click(t, "Settings", "Phone alerts", "On")
		if want := [][]string{{exe, "phone", "window", "--on"}}; !reflect.DeepEqual(m.startedWindows(), want) {
			t.Fatalf("On started %q; want %q", m.startedWindows(), want)
		}
		if _, err := os.Stat(m.configFile); !os.IsNotExist(err) {
			t.Errorf("On wrote the config file itself (%v); want the window to", err)
		}

		// The window turned them on: the item is checked, and a click turns them off.
		if err := config.Set(m.configFile, "phone.enabled", "true"); err != nil {
			t.Fatal(err)
		}
		m.waitFor(t, "On to be checked", func() bool {
			it, _ := m.host.item("Settings", "Phone alerts", "On")
			return it.Checked
		})
		m.host.click(t, "Settings", "Phone alerts", "On")
		if c, _ := config.Load(m.configFile); c.Phone.Enabled {
			t.Error("a click on the checked On left phone.enabled true")
		}
		if len(m.startedWindows()) != 1 {
			t.Errorf("turning Phone alerts off started %q", m.startedWindows()[1:])
		}

		m.host.click(t, "Settings", "Phone alerts", "Also when an agent finishes")
		if c, _ := config.Load(m.configFile); !c.Phone.Events.Done {
			t.Error("the first click left phone.events.done false")
		}
		m.waitFor(t, "the item to be checked", func() bool {
			it, _ := m.host.item("Settings", "Phone alerts", "Also when an agent finishes")
			return it.Checked
		})
		m.host.click(t, "Settings", "Phone alerts", "Also when an agent finishes")
		if c, _ := config.Load(m.configFile); c.Phone.Events.Done {
			t.Error("the second click left phone.events.done true")
		}

		m.host.click(t, "Settings", "Phone alerts", "Channel name…")
		if got := m.startedWindows(); len(got) != 2 || !slices.Equal(got[1], []string{exe, "phone", "window"}) {
			t.Errorf("Channel name… started %q; want %q", got, []string{exe, "phone", "window"})
		}
		if strings.Contains(readFile(t, m.configFile), "channel") {
			t.Errorf("the Tray wrote a Channel name:\n%s", readFile(t, m.configFile))
		}

		m.windowsMu.Lock()
		m.windowErr = errors.New("the program can't be started")
		m.windowsMu.Unlock()
		m.host.click(t, "Settings", "Phone alerts", "Channel name…")
		if it, ok := m.host.item("✗ "); !ok || !strings.Contains(it.Label, "the program can't be started") {
			t.Errorf("menu %v; want the reason in the header", labels(m.host.current().Menu))
		}
	})

	t.Run("SPEC-Tray-001-AC-12 a quick setting on a broken config file shows its error", func(t *testing.T) {
		m := newMachine(t)
		_ = os.WriteFile(m.configFile, []byte("{broken"), 0o600)
		m.foreground(t)
		m.host.click(t, "Settings", "Desktop notifications")
		if got := readFile(t, m.configFile); got != "{broken" {
			t.Errorf("the broken file changed: %q", got)
		}
		if it, ok := m.host.item("✗ "); !ok || !strings.Contains(it.Label, "(E_CONFIG_PARSE)") {
			t.Errorf("menu %v; want the E_CONFIG_PARSE message in the header (EC-15)", labels(m.host.current().Menu))
		}
	})
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestNotificationActivator(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-41 the Tray takes a clicked notification straight from Windows and goes to its Session", func(t *testing.T) {
		m := newMachine(t)
		m.writeSession(t, keyOf(1), alert.EventWaiting, time.Now(), 0, 1)
		var mu sync.Mutex
		var asked []string
		m.goTo = func(s alert.Session) tray.Result {
			mu.Lock()
			asked = append(asked, s.Key)
			mu.Unlock()
			return tray.Result{Level: tray.LevelPane, Method: "fake"}
		}
		ctx, cancel := context.WithCancel(m.ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			m.run(ctx, "tray", "--foreground")
		}()
		m.waitFor(t, "the Tray to serve the activator", func() bool {
			m.activator.mu.Lock()
			defer m.activator.mu.Unlock()
			return m.activator.handler != nil
		})
		for _, args := range []string{"agentbell:go?session=" + keyOf(1), "agentbell:go?session=ZZZ", "", "https://example.com/"} {
			if !m.activator.click(args) {
				t.Fatalf("no one serves the activator for %q", args)
			}
		}
		m.waitFor(t, "Go to", func() bool {
			mu.Lock()
			defer mu.Unlock()
			return len(asked) > 0
		})
		time.Sleep(50 * time.Millisecond) // the bad clicks have had their time
		mu.Lock()
		if want := []string{keyOf(1)}; !slices.Equal(asked, want) {
			t.Errorf("Go to asked for %v; want %v", asked, want)
		}
		mu.Unlock()
		if !strings.Contains(m.log(), "cmd=tray agent=claude-code event= outcome=go:pane code=") {
			t.Errorf("the click isn't logged:\n%s", m.log())
		}
		cancel()
		<-done
		if m.activator.click("agentbell:go?session=" + keyOf(1)) {
			t.Error("the stopped Tray still serves the activator")
		}
	})

	t.Run("SPEC-Tray-001-AC-41 a Tray whose activator can't be served still runs", func(t *testing.T) {
		m := newMachine(t)
		m.activator.err = errors.New("no COM here")
		m.foreground(t)
		m.activator.mu.Lock()
		defer m.activator.mu.Unlock()
		if m.activator.served != 0 {
			t.Errorf("served %d times", m.activator.served)
		}
	})

	t.Run("SPEC-Tray-001-AC-42 go -Embedding, which Windows starts for a click no Tray takes, takes that click and goes to its Session", func(t *testing.T) {
		m := newMachine(t)
		m.writeSession(t, keyOf(2), alert.EventWaiting, time.Now(), 0, 1)
		got := make(chan ran, 1)
		go func() { got <- m.run(m.ctx, "go", "-Embedding") }()
		m.waitFor(t, "go to serve the activator", func() bool {
			return m.activator.click("agentbell:go?session=" + keyOf(2))
		})
		r := <-got
		if r.exit != 0 || !strings.Contains(r.stdout, "brought to the front") {
			t.Errorf("go -Embedding: %+v", r)
		}
		if !strings.Contains(m.log(), "cmd=go agent=claude-code event= outcome=go:pane code=") {
			t.Errorf("the click isn't logged:\n%s", m.log())
		}
		if m.activator.click("agentbell:go?session=" + keyOf(2)) {
			t.Error("go still serves the activator after its click")
		}
	})

	t.Run("SPEC-Tray-001-AC-42 go -Embedding with no click, or no activator, is E_NO_CLICK", func(t *testing.T) {
		m := newMachine(t)
		t.Cleanup(tray.SetClickWait(50 * time.Millisecond))
		if r := m.run(m.ctx, "go", "-Embedding"); r.exit != 1 || !strings.Contains(r.stderr, "(E_NO_CLICK)") {
			t.Errorf("no click: %+v", r)
		}
		if m.activator.click("x") {
			t.Error("go still serves the activator")
		}
		m.activator.err = errors.New("no COM here")
		if r := m.run(m.ctx, "go", "-Embedding"); r.exit != 1 || !strings.Contains(r.stderr, "no COM here") {
			t.Errorf("no activator: %+v", r)
		}
		if !strings.Contains(m.log(), "cmd=go agent= event= outcome=failed code=E_NO_CLICK") {
			t.Errorf("not logged:\n%s", m.log())
		}
		// A key given with it is gone to as always.
		m.activator.err = nil
		m.writeSession(t, keyOf(3), alert.EventWaiting, time.Now(), 0, 1)
		if r := m.run(m.ctx, "go", "-Embedding", keyOf(3)); r.exit != 0 {
			t.Errorf("go -Embedding <key>: %+v", r)
		}
	})
}

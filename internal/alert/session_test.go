// SPDX-License-Identifier: MIT

package alert_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/alert/desktop"
	"github.com/astro05/AgentBell/internal/platform"
)

// echoMapper maps every call to the Event of its --event, with a fixed session and folder.
type echoMapper struct {
	id, name, session, folder string
}

func (m echoMapper) AgentID() string                       { return m.id }
func (m echoMapper) AgentName() string                     { return m.name }
func (echoMapper) Host(func(string) string) (bool, string) { return false, "" }
func (m echoMapper) Map(in alert.HookInput) (alert.Mapped, bool) {
	e := in.Event
	if e == "" {
		e = alert.EventDone
	}
	return alert.Mapped{Event: e, Session: m.session, Folder: m.folder}, true
}

// hash16 is the first 16 hex characters of SHA-256 of s: how the spec writes a key.
func hash16(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:16]
}

// sessionsOf is the Session folder of a machine whose state is under state.
func sessionsOf(state string) string { return filepath.Join(state, "agentbell", "sessions") }

// sessionFiles reads every Session file of the folder, by name.
func sessionFiles(t *testing.T, state string) map[string]map[string]any {
	t.Helper()
	files := map[string]map[string]any{}
	entries, _ := os.ReadDir(sessionsOf(state))
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(sessionsOf(state), e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}
		files[e.Name()] = v
	}
	return files
}

// clockAt is a clock the test moves.
type clockAt struct{ t time.Time }

func (c *clockAt) now() time.Time { return c.t }

// chainOf is a process table that answers with procs named exes, pids 101, 102, …
func chainOf(exes ...string) func(int, int) ([]platform.Proc, error) {
	return func(int, int) ([]platform.Proc, error) {
		var chain []platform.Proc
		for i, exe := range exes {
			chain = append(chain, platform.Proc{PID: 101 + i, Start: time.UnixMilli(1_700_000_000_000 + int64(i)).UTC(), Exe: exe})
		}
		return chain, nil
	}
}

func TestSessionState(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-51 running is an Event that only records the Session state", func(t *testing.T) {
		if e, ok := alert.ParseEvent("running"); !ok || e != alert.EventRunning {
			t.Fatalf(`ParseEvent("running") = %q, %v`, e, ok)
		}
		state := t.TempDir()
		clock := &clockAt{time.Date(2026, 12, 18, 13, 0, 0, 0, time.UTC)}
		m := machine{
			state:   state,
			now:     clock.now,
			config:  `{"desktopNotification": {"enabled": true}, "cooldownSeconds": 3}`,
			mappers: []alert.EventMapper{echoMapper{id: "fake", name: "Fake", session: "s"}},
		}
		got := m.run(t, "notify", "--agent", "fake", "--event", "running")
		got.silent(t, "running")
		if len(got.started) != 0 {
			t.Errorf("running started %q; want nothing", got.started)
		}
		if entries, _ := os.ReadDir(filepath.Join(state, "agentbell", "cooldown")); len(entries) != 0 {
			t.Errorf("running touched the Cooldown: %d files", len(entries))
		}
		if want := []string{"level=info cmd=notify agent=fake event=running outcome=recorded code="}; !slices.Equal(got.log, want) {
			t.Errorf("log = %q; want %q", got.log, want)
		}
		files := sessionFiles(t, state)
		if len(files) != 1 || files[hash16("fake\x00s")+".json"]["event"] != "running" {
			t.Errorf("Session files = %v; want one with event running", files)
		}

		clock.t = clock.t.Add(time.Second)
		got = m.run(t, "notify", "--agent", "fake", "--event", "done")
		if len(got.started) != 1 {
			t.Errorf("done 1 s after running started %d processes; want one (EC-40)", len(got.started))
		}
	})

	t.Run("SPEC-Alert-001-AC-52 the Session file holds the Origin and the Focus target, never the payload or the session id", func(t *testing.T) {
		state := t.TempDir()
		folder := filepath.Join(t.TempDir(), "Work", "api")
		clock := &clockAt{time.Date(2026, 12, 18, 13, 0, 0, 0, time.UTC)}
		m := machine{
			state:     state,
			now:       clock.now,
			mappers:   []alert.EventMapper{echoMapper{id: "claude-code", name: "Claude Code", session: "SESSION-ID-7Q", folder: folder}},
			vars:      map[string]string{"TERM_PROGRAM": "WezTerm", "WEZTERM_PANE": "7", "WINDOWID": strings.Repeat("9", 300)},
			ancestors: chainOf("bash", "node", "zsh"),
		}
		notify := func(event string) {
			m.stdin = strings.NewReader(`{"session_id":"SESSION-ID-7Q","message":"SECRET-PAYLOAD-123"}`)
			m.run(t, "notify", "--agent", "claude-code", "--event", event)
		}
		notify("waiting")
		name := hash16("claude-code\x00SESSION-ID-7Q") + ".json"
		first := sessionFiles(t, state)[name]
		if first == nil {
			t.Fatalf("no Session file %s", name)
		}
		keys := slices.Sorted(func(yield func(string) bool) {
			for k := range first {
				if !yield(k) {
					return
				}
			}
		})
		want := []string{"agent", "agentName", "event", "focus", "folder", "key", "place", "project", "schemaVersion", "since", "terminal", "updated"}
		if !slices.Equal(keys, want) {
			t.Errorf("fields = %v; want %v", keys, want)
		}
		for field, value := range map[string]any{
			"schemaVersion": 1.0, "agent": "claude-code", "agentName": "Claude Code", "event": "waiting",
			"project": "api", "place": desktop.Place(folder), "terminal": "WezTerm", "folder": filepath.Clean(folder),
			"since": "2026-12-18T13:00:00.000Z",
		} {
			if first[field] != value {
				t.Errorf("%s = %v; want %v", field, first[field], value)
			}
		}
		focus := first["focus"].(map[string]any)
		if ids := focus["ids"].(map[string]any); len(ids) != 1 || ids["WEZTERM_PANE"] != "7" {
			t.Errorf("ids = %v; want only WEZTERM_PANE 7 (WINDOWID is too long)", ids)
		}
		if agent := focus["agent"].(map[string]any); agent["exe"] != "node" || agent["pid"] != 102.0 {
			t.Errorf("the Agent process = %v; want node, the nearest that isn't a shell", agent)
		}
		if chain := focus["chain"].([]any); len(chain) != 3 {
			t.Errorf("chain = %v; want 3 processes", chain)
		}

		clock.t = clock.t.Add(10 * time.Second)
		notify("waiting")
		if got := sessionFiles(t, state)[name]; got["since"] != first["since"] || got["updated"] != "2026-12-18T13:00:10.000Z" {
			t.Errorf("a second waiting: since %v, updated %v; want since kept", got["since"], got["updated"])
		}
		clock.t = clock.t.Add(10 * time.Second)
		notify("done")
		if got := sessionFiles(t, state)[name]; got["since"] != "2026-12-18T13:00:20.000Z" || got["event"] != "done" {
			t.Errorf("done: since %v, event %v; want a new since", got["since"], got["event"])
		}

		_ = filepath.WalkDir(state, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, _ := os.ReadFile(path)
			if bytes.Contains(b, []byte("SECRET-PAYLOAD-123")) || bytes.Contains(b, []byte("SESSION-ID-7Q")) {
				t.Errorf("%s holds the payload or the session id (INV-05)", path)
			}
			return nil
		})
	})

	t.Run("SPEC-Alert-001-AC-72 the Origin names the app or IDE an Agent runs in", func(t *testing.T) {
		const notificationOnly = `{"sound": {"enabled": false}, "desktopNotification": {"enabled": true}}`
		folder := filepath.Join(t.TempDir(), "Work", "api")
		for _, tc := range []struct {
			what          string
			chain         []string
			vars          map[string]string
			title         string // what follows the project in the title
			terminal, app string // the Session's
		}{
			{"the Agent's parent is Cursor", []string{"bash.exe", "cursor-agent.exe", "Cursor.exe"}, nil, " in Cursor", "", "Cursor"},
			{"VS Code started from Windows Terminal, the Agent in its panel", []string{"claude.exe", "Code.exe", "explorer.exe"}, map[string]string{"WT_SESSION": "x"}, " in VS Code", "", "VS Code"},
			{"a terminal inside Cursor", []string{"claude.exe", "pwsh.exe", "Cursor.exe"}, map[string]string{"TERM_PROGRAM": "vscode"}, " in VS Code", "VS Code", ""},
			{"no terminal, an app further up", []string{"node", "sh", "launcher", "cursor"}, nil, " in Cursor", "", "Cursor"},
			{"an app the table doesn't name", []string{"claude.exe", "SomeApp.exe"}, nil, "", "", ""},
		} {
			state := t.TempDir()
			var shown []alert.Notification
			m := machine{
				state: state, config: notificationOnly, vars: tc.vars, ancestors: chainOf(tc.chain...),
				notifiers: []alert.Notifier{scriptedNotifier{name: "fake", shown: &shown}},
			}
			_, got := m.dispatch(t, alert.Request{Agent: "fake", Event: alert.EventDone, Folder: folder})
			if len(got.started) != 1 {
				t.Fatalf("%s: %d background processes started; want 1", tc.what, len(got.started))
			}
			background := m.run(t, got.started[0]...)
			if want := "fake \u00b7 api" + tc.title + ": finished"; len(shown) != 1 || shown[0].Title != want {
				t.Errorf("%s: shown %+v; want the title %q", tc.what, shown, want)
			}
			files := sessionFiles(t, state)
			if len(files) != 1 {
				t.Fatalf("%s: %d Session files; want 1", tc.what, len(files))
			}
			for _, f := range files {
				app, has := f["app"]
				if f["terminal"] != tc.terminal || (tc.app == "" && has) || (tc.app != "" && app != tc.app) {
					t.Errorf("%s: the Session file has terminal %q and app %v; want %q and %q", tc.what, f["terminal"], app, tc.terminal, tc.app)
				}
			}
			sessions := alert.ReadSessions(platform.Dirs{State: filepath.Join(state, "agentbell")})
			if len(sessions) != 1 || sessions[0].Terminal != tc.terminal || sessions[0].App != tc.app {
				t.Errorf("%s: ReadSessions = %+v; want terminal %q and app %q", tc.what, sessions, tc.terminal, tc.app)
			}
			for _, record := range slices.Concat(got.log, background.log) {
				if strings.Contains(record, "Cursor") || strings.Contains(record, "VS Code") {
					t.Errorf("%s: the log record %q holds the app", tc.what, record)
				}
			}
		}

		// _alert takes an app where it takes a terminal, and nothing else.
		var shown []alert.Notification
		m := machine{config: notificationOnly, notifiers: []alert.Notifier{scriptedNotifier{name: "fake", shown: &shown}}}
		m.run(t, "_alert", "--agent", "codex", "--event", "done", "--project", "api", "--terminal", "Cursor")
		if len(shown) != 1 || shown[0].Title != "codex \u00b7 api in Cursor: finished" {
			t.Errorf("--terminal Cursor: shown %+v", shown)
		}
		shown = nil
		got := m.run(t, "_alert", "--agent", "codex", "--event", "done", "--project", "api", "--terminal", "Foo")
		if len(shown) != 0 || len(got.log) != 1 || !strings.Contains(got.log[0], "code=E_USAGE") {
			t.Errorf("--terminal Foo: shown %+v, log %q; want nothing shown and E_USAGE", shown, got.log)
		}
	})

	t.Run("SPEC-Alert-001-AC-53 the Session key is the Cooldown key, or the Agent and the place", func(t *testing.T) {
		state := t.TempDir()
		folder := filepath.Join(t.TempDir(), "api")
		m := machine{state: state}
		m.dispatch(t, alert.Request{Agent: "a", Session: "s1", Event: alert.EventDone})
		m.vars = map[string]string{"TERM_PROGRAM": "WezTerm"}
		m.dispatch(t, alert.Request{Agent: "a", Event: alert.EventWaiting, Folder: folder})
		m.vars = map[string]string{"WT_SESSION": "x"}
		m.dispatch(t, alert.Request{Agent: "a", Event: alert.EventWaiting, Folder: folder})
		m.dispatch(t, alert.Request{Event: alert.EventDone})

		files := sessionFiles(t, state)
		want := []string{hash16("a\x00s1") + ".json", hash16("a\x00place:"+desktop.Place(folder)) + ".json"}
		slices.Sort(want)
		got := slices.Sorted(func(yield func(string) bool) {
			for k := range files {
				if !yield(k) {
					return
				}
			}
		})
		if !slices.Equal(got, want) {
			t.Errorf("Session files = %v; want %v (EC-42, EC-43)", got, want)
		}
	})

	t.Run("SPEC-Alert-001-AC-54 a late running doesn't replace the Event before it", func(t *testing.T) {
		state := t.TempDir()
		clock := &clockAt{time.Date(2026, 12, 18, 13, 0, 0, 0, time.UTC)}
		m := machine{state: state, now: clock.now}
		r := alert.Request{Agent: "a", Session: "s", Event: alert.EventWaiting}
		m.dispatch(t, r)
		path := filepath.Join(sessionsOf(state), hash16("a\x00s")+".json")
		before, _ := os.ReadFile(path)

		clock.t = clock.t.Add(100 * time.Millisecond)
		r.Event = alert.EventRunning
		m.dispatch(t, r)
		if after, _ := os.ReadFile(path); !bytes.Equal(after, before) {
			t.Errorf("a running 100 ms after waiting changed the file:\n%s\n%s", before, after)
		}
		clock.t = clock.t.Add(1900 * time.Millisecond)
		m.dispatch(t, r)
		s, ok := alert.ReadSession(platform.Dirs{State: filepath.Join(state, "agentbell")}, hash16("a\x00s"))
		if !ok || s.Event != alert.EventRunning || !s.Since.Equal(clock.t) {
			t.Errorf("after 2 s: %+v, %v; want running since %v", s, ok, clock.t)
		}
	})

	t.Run("SPEC-Alert-001-AC-55 the Session state can't change an Alert", func(t *testing.T) {
		state := t.TempDir()
		if err := os.MkdirAll(filepath.Join(state, "agentbell"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(sessionsOf(state), []byte("in the way"), 0o600); err != nil {
			t.Fatal(err)
		}
		outcome, got := machine{state: state}.dispatch(t, alert.Request{Agent: "a", Event: alert.EventDone})
		if want := []string{"level=info cmd=notify agent=a event=done outcome=handed-off code="}; outcome != alert.OutcomeHandedOff || !slices.Equal(got.log, want) {
			t.Errorf("with sessions/ blocked: %s, %q; want handed-off, %q (EC-44)", outcome, got.log, want)
		}

		state = t.TempDir()
		m := machine{state: state, ancestors: func(int, int) ([]platform.Proc, error) { return nil, errors.New("no table") }}
		if outcome, _ := m.dispatch(t, alert.Request{Agent: "a", Session: "s", Event: alert.EventDone}); outcome != alert.OutcomeHandedOff {
			t.Errorf("without a process table: %s", outcome)
		}
		focus := sessionFiles(t, state)[hash16("a\x00s")+".json"]["focus"].(map[string]any)
		if _, has := focus["chain"]; has {
			t.Errorf("focus = %v; want no chain", focus)
		}
		if _, has := focus["agent"]; has {
			t.Errorf("focus = %v; want no Agent process", focus)
		}
	})

	t.Run("SPEC-Alert-001-AC-56 the Agent process is the caller's, or the nearest ancestor that isn't a shell", func(t *testing.T) {
		child := platform.Proc{PID: 4242, Start: time.UnixMilli(1_700_000_000_123).UTC(), Exe: "tool"}
		for _, tc := range []struct {
			name    string
			chain   []string
			process *platform.Proc
			want    string
		}{
			{"the Wrapper's child", []string{"bash"}, &child, "tool"},
			{"a Hook run through sh -c by Node.js", []string{"sh", "node", "zsh"}, nil, "node"},
			{"shells only", []string{"cmd.exe", "powershell.exe"}, nil, ""},
			{"an Agent under bash", []string{"bash", "claude"}, nil, "claude"},
		} {
			state := t.TempDir()
			m := machine{state: state, ancestors: chainOf(tc.chain...)}
			m.dispatch(t, alert.Request{Agent: "a", Session: "s", Event: alert.EventDone, Process: tc.process})
			s, _ := alert.ReadSession(platform.Dirs{State: filepath.Join(state, "agentbell")}, hash16("a\x00s"))
			if s.Focus.Agent.Exe != tc.want {
				t.Errorf("%s: the Agent process is %q; want %q", tc.name, s.Focus.Agent.Exe, tc.want)
			}
			if tc.process != nil && s.Focus.Agent != child {
				t.Errorf("%s: %+v; want %+v", tc.name, s.Focus.Agent, child)
			}
		}
	})

	t.Run("SPEC-Alert-001-AC-57 the Session state is written whatever the settings decide", func(t *testing.T) {
		for _, tc := range []struct {
			config string
			want   alert.Outcome
		}{
			{`{"events": {"waiting": false}}`, alert.OutcomeSkippedEventOff},
			{`{"agents": {"codex": {"muted": true}}}`, alert.OutcomeSkippedMuted},
		} {
			state := t.TempDir()
			outcome, _ := machine{state: state, config: tc.config}.dispatch(t, alert.Request{Agent: "codex", Event: alert.EventWaiting})
			if outcome != tc.want {
				t.Errorf("%s: %s; want %s", tc.config, outcome, tc.want)
			}
			sessions := alert.ReadSessions(platform.Dirs{State: filepath.Join(state, "agentbell")})
			if len(sessions) != 1 || sessions[0].Event != alert.EventWaiting {
				t.Errorf("%s: Sessions %+v; want one waiting", tc.config, sessions)
			}
		}
	})
}

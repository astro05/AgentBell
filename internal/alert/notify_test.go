// SPDX-License-Identifier: MIT

package alert_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
)

// fakeMapper is an Integration's EventMapper: it records what Map is given and answers as told.
type fakeMapper struct {
	id, name string
	hostVar  string       // the Agent is the running one when this variable is set; its value is the session
	out      alert.Mapped // what Map returns
	ignore   bool         // Map returns ok=false
	calls    []alert.HookInput
}

func (m *fakeMapper) AgentID() string   { return m.id }
func (m *fakeMapper) AgentName() string { return m.name }

func (m *fakeMapper) Host(getenv func(string) string) (bool, string) {
	if m.hostVar == "" || getenv(m.hostVar) == "" {
		return false, ""
	}
	return true, getenv(m.hostVar)
}

func (m *fakeMapper) Map(in alert.HookInput) (alert.Mapped, bool) {
	m.calls = append(m.calls, in)
	return m.out, !m.ignore
}

// idlePlayer is a usable player. The foreground must never play: only the background does.
type idlePlayer struct{}

func (idlePlayer) Name() string { return "idle" }

func (idlePlayer) Play(context.Context, alert.Sound) error {
	return errors.New("the foreground played a Sound")
}

// machine is what one test gives AgentBell: its Integrations, players, environment and stdin.
type machine struct {
	mappers    []alert.EventMapper
	players    []alert.Player                              // the usable players; nil: one that is never asked to play
	noPlayer   bool                                        // no usable player
	notifiers  []alert.Notifier                            // the usable notifiers; nil: none
	broken     bool                                        // looking for players panics: a programming mistake
	deadline   time.Duration                               // how long the background alert process may run; 0: as in the product
	bell       bool                                        // there is a terminal whose bell can ring
	startFails bool                                        // the background process can't be started
	vars       map[string]string                           // environment variables
	config     string                                      // the text of the config file; "": there is none
	stdin      io.Reader                                   // nil: empty
	state      string                                      // the folder that holds the state folder; "": one of this run's own
	now        func() time.Time                            // the clock; nil: the real one
	host       *alert.Host                                 // what the doctor section reads of the machine; nil: this one
	getwd      func() (string, error)                      // the folder AgentBell runs in; nil: one that fails, so there is no Origin
	color      bool                                        // stdout is a terminal that shows colour
	width      int                                         // stdout is a terminal this wide; 0: not a terminal
	stdout     *bytes.Buffer                               // where stdout goes, for a test that watches it while it grows; nil: a buffer of its own
	ancestors  func(pid, max int) ([]platform.Proc, error) // the process table; nil: an empty chain
	// phone sends the Phone alert; nil: no Alert has one
	phone func(ctx context.Context, e cli.Env, p alert.PhoneAlert) (outcome, code string)
}

// ran is what one command did, as far as anyone outside can tell.
type ran struct {
	exit           int
	stdout, stderr string
	started        [][]string // the arguments, after the program, of each background process started
	bells          int        // times the terminal bell rang
	log            []string   // the log's records, without their time
}

// run runs `agentbell <args>` on m, with a state folder of its own.
func (m machine) run(t *testing.T, args ...string) ran {
	t.Helper()
	return m.exec(t, nil, args...)
}

// dispatch hands r to Dispatch the way another command of AgentBell does (the Wrapper, `run`),
// and returns what Dispatch answered.
func (m machine) dispatch(t *testing.T, r alert.Request) (alert.Outcome, ran) {
	t.Helper()
	var outcome alert.Outcome
	got := m.exec(t, func(a *alert.Alerter) cli.Command {
		return cli.Command{Name: "run", Run: func(ctx context.Context, env cli.Env, _ []string) error {
			outcome = a.Dispatch(ctx, env, r)
			return nil
		}}
	}, "run")
	return outcome, got
}

// exec runs `agentbell <args>` on m; with other, AgentBell has that command too.
func (m machine) exec(t *testing.T, other func(*alert.Alerter) cli.Command, args ...string) ran {
	t.Helper()
	state := m.state
	if state == "" {
		state = t.TempDir()
	}
	var got ran
	alerter := alert.New(alert.Deps{
		Mappers: m.mappers,
		Players: func(cli.Env) []alert.Player {
			switch {
			case m.broken:
				panic("boom")
			case m.noPlayer:
				return nil
			case m.players != nil:
				return m.players
			}
			return []alert.Player{idlePlayer{}}
		},
		Notifiers: func(cli.Env) []alert.Notifier { return m.notifiers },
		Host: func(cli.Env) alert.Host {
			if m.host != nil {
				return *m.host
			}
			return alert.Host{GOOS: runtime.GOOS}
		},
		Getwd: func() (string, error) {
			if m.getwd != nil {
				return m.getwd()
			}
			return "", errors.New("no working folder")
		},
		Phone: m.phone,
	})
	if m.deadline != 0 {
		alerter.SetDeadline(m.deadline)
	}
	ancestors := m.ancestors
	if ancestors == nil {
		ancestors = func(int, int) ([]platform.Proc, error) { return nil, nil }
	}
	alerter.SetAncestors(ancestors)
	alerter.SetStart(func(argv, _ []string) error {
		if m.startFails {
			return errors.New("the program can't be started")
		}
		got.started = append(got.started, argv[1:])
		return nil
	})
	alerter.SetBell(func() bool {
		if m.bell {
			got.bells++
		}
		return m.bell
	})

	stdin := m.stdin
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	commands := alerter.Commands()
	if other != nil {
		commands = append(commands, other(alerter))
	}
	configFile := ""
	if m.config != "" {
		configFile = filepath.Join(state, "config.json")
		if err := os.WriteFile(configFile, []byte(m.config), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var stderr bytes.Buffer
	stdout := m.stdout
	if stdout == nil {
		stdout = &bytes.Buffer{}
	}
	got.exit = cli.Run(context.Background(), commands, args, cli.Env{
		Stdin:  stdin,
		Stdout: stdout,
		Stderr: &stderr,
		Now:    m.now,
		Console: func(w io.Writer) (int, bool) {
			if w == stdout {
				return m.width, m.color
			}
			return 0, false
		},
		Getenv: func(name string) string {
			switch name {
			case "XDG_STATE_HOME", "XDG_CACHE_HOME", "LOCALAPPDATA":
				return state
			case "AGENTBELL_CONFIG":
				return configFile
			}
			return m.vars[name]
		},
	})
	got.stdout, got.stderr = stdout.String(), stderr.String()

	if b, err := os.ReadFile(filepath.Join(state, "agentbell", "agentbell.log")); err == nil {
		for _, line := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
			_, record, _ := strings.Cut(line, " ") // without the time
			record, _, _ = strings.Cut(record, " duration_ms=")
			got.log = append(got.log, record)
		}
	}
	return got
}

// silent reports a Silent command that was not: INV-01.
func (r ran) silent(t *testing.T, what string) {
	t.Helper()
	if r.exit != 0 || r.stdout != "" || r.stderr != "" {
		t.Errorf("%s: exit %d, stdout %q, stderr %q; want exit 0 and no output", what, r.exit, r.stdout, r.stderr)
	}
}

func TestNotifyMapping(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-06 the Agent's mapper turns the hook call into the Alert", func(t *testing.T) {
		const payload = `{"hook_event_name":"Notification","message":"Allow the edit?"}`
		fake := &fakeMapper{id: "fake", name: "Fake Agent", out: alert.Mapped{Event: alert.EventWaiting, Session: "s-1", Message: "Allow the edit?"}}
		m := machine{
			mappers: []alert.EventMapper{fake},
			vars:    map[string]string{"FAKE_MARK": "from the environment in use"},
			stdin:   strings.NewReader(payload),
		}

		got := m.run(t, "notify", "--agent", "fake", "--event", "waiting")

		got.silent(t, "notify")
		if len(fake.calls) != 1 {
			t.Fatalf("Map was called %d times; want once", len(fake.calls))
		}
		in := fake.calls[0]
		if string(in.Payload) != payload || in.Event != alert.EventWaiting || in.Getenv == nil || in.Getenv("FAKE_MARK") != "from the environment in use" {
			t.Errorf("Map got payload %q, Event %q; want the payload as sent, Event waiting and the Getenv in use", in.Payload, in.Event)
		}
		if wantArgs := []string{"_alert", "--agent", "fake", "--event", "waiting"}; len(got.started) != 1 || !slices.Equal(got.started[0], wantArgs) {
			t.Errorf("the background process was started as %q; want once, as %q", got.started, wantArgs)
		}
		if wantLog := []string{"level=info cmd=notify agent=fake event=waiting outcome=handed-off code="}; !slices.Equal(got.log, wantLog) {
			t.Errorf("the log has %q; want %q", got.log, wantLog)
		}

		// The mapper's Event wins over the flag's.
		fake.out = alert.Mapped{Event: alert.EventDone}
		m.stdin = strings.NewReader(payload)
		got = m.run(t, "notify", "--agent", "fake", "--event", "waiting")
		if wantArgs := []string{"_alert", "--agent", "fake", "--event", "done"}; len(got.started) != 1 || !slices.Equal(got.started[0], wantArgs) {
			t.Errorf("mapped to done: the background process was started as %q; want once, as %q", got.started, wantArgs)
		}

		// A call the mapper says must not alert.
		fake.ignore = true
		m.stdin = strings.NewReader(payload)
		got = m.run(t, "notify", "--agent", "fake", "--event", "waiting")
		got.silent(t, "an ignored call")
		if len(got.started) != 0 {
			t.Errorf("an ignored call: %d processes started; want none", len(got.started))
		}
		if wantLog := []string{"level=info cmd=notify agent=fake event=waiting outcome=skipped-ignored code="}; !slices.Equal(got.log, wantLog) {
			t.Errorf("an ignored call: the log has %q; want %q", got.log, wantLog)
		}

		// The Session of the Alert is the one the Cooldown counts for. (Its Message: alert_test.go.)
		fake.ignore, fake.out = false, alert.Mapped{Event: alert.EventWaiting, Session: "s-1"}
		m.stdin, m.state = strings.NewReader(payload), t.TempDir()
		m.run(t, "notify", "--agent", "fake")
		if got, want := cooldownFiles(t, m.state), []string{cooldownKey("fake", "s-1") + ".last"}; !slices.Equal(got, want) {
			t.Errorf("the Cooldown's folder holds %q; want %q, the key of fake and s-1", got, want)
		}
	})

	t.Run("SPEC-Alert-001-AC-07 a JSON object as the last argument is the payload", func(t *testing.T) {
		const payload = `{"type":"agent-turn-complete"}`
		fake := &fakeMapper{id: "fake", name: "Fake Agent", out: alert.Mapped{Event: alert.EventDone}}
		m := machine{mappers: []alert.EventMapper{fake}}

		got := m.run(t, "notify", "--agent", "fake", payload)

		got.silent(t, "a JSON argument")
		if len(fake.calls) != 1 || string(fake.calls[0].Payload) != payload {
			t.Errorf("a JSON argument: Map got %d calls, payload %q; want one call with the argument as its payload", len(fake.calls), payloads(fake))
		}
		if wantLog := []string{"level=info cmd=notify agent=fake event=done outcome=handed-off code="}; !slices.Equal(got.log, wantLog) {
			t.Errorf("a JSON argument: the log has %q; want %q", got.log, wantLog)
		}

		// An argument that is not a JSON object is no payload; the Alert still happens.
		for _, arg := range []string{"not-json", `["a","list"]`, `{"cut":`} {
			fake.calls = nil
			got = m.run(t, "notify", "--agent", "fake", arg)
			got.silent(t, arg)
			if len(fake.calls) != 1 || fake.calls[0].Payload != nil {
				t.Errorf("%s: Map got %d calls, payload %q; want one call without a payload", arg, len(fake.calls), payloads(fake))
			}
			wantLog := []string{
				"level=warn cmd=notify agent=fake event=done outcome=handed-off code=E_NOTIFY_INPUT",
			}
			if !slices.Equal(got.log, wantLog) {
				t.Errorf("%s: the log has %q; want %q", arg, got.log, wantLog)
			}
		}
	})
}

func TestNotifyFlags(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-09 an unknown --event value is treated as absent", func(t *testing.T) {
		fake := &fakeMapper{id: "fake", name: "Fake Agent", out: alert.Mapped{Event: alert.EventWaiting}}

		got := machine{mappers: []alert.EventMapper{fake}}.run(t, "notify", "--agent", "fake", "--event", "finish")

		got.silent(t, "with a mapper")
		if len(fake.calls) != 1 || fake.calls[0].Event != "" {
			t.Errorf("with a mapper: Map got %d calls; want one, with Event \"\"", len(fake.calls))
		}
		wantLog := []string{
			"level=warn cmd=notify agent=fake event=waiting outcome=handed-off code=E_NOTIFY_INPUT",
		}
		if !slices.Equal(got.log, wantLog) {
			t.Errorf("with a mapper: the log has %q; want %q", got.log, wantLog)
		}

		// With no mapper, the Alert is done.
		got = machine{}.run(t, "notify", "--agent", "fake", "--event", "finish")
		got.silent(t, "without a mapper")
		if wantArgs := []string{"_alert", "--agent", "fake", "--event", "done"}; len(got.started) != 1 || !slices.Equal(got.started[0], wantArgs) {
			t.Errorf("without a mapper: the background process was started as %q; want once, as %q", got.started, wantArgs)
		}
		wantLog = []string{
			"level=warn cmd=notify agent=fake event=done outcome=handed-off code=E_NOTIFY_INPUT",
		}
		if !slices.Equal(got.log, wantLog) {
			t.Errorf("without a mapper: the log has %q; want %q", got.log, wantLog)
		}

		// A valid --event with no mapper is the Alert's Event; none at all means done.
		for event, want := range map[string]alert.Event{"error": alert.EventError, "": alert.EventDone} {
			args := []string{"notify", "--agent", "fake"}
			if event != "" {
				args = append(args, "--event", event)
			}
			got = machine{}.run(t, args...)
			if wantArgs := []string{"_alert", "--agent", "fake", "--event", string(want)}; len(got.started) != 1 || !slices.Equal(got.started[0], wantArgs) || len(got.log) != 1 {
				t.Errorf("--event %q without a mapper: started %q, log %q; want one %s Alert and one record", event, got.started, got.log, want)
			}
		}
	})
}

func TestNotifyOneRecord(t *testing.T) {
	// One log record per call (§3.2). It has one code: why the Alert wasn't given as asked comes
	// before an input that was ignored, and of several such inputs the first one found counts.
	t.Run("SPEC-Alert-001-AC-09 a call writes one record, whatever was wrong with its input", func(t *testing.T) {
		held, hold := io.Pipe() // a stdin that never ends: E_PAYLOAD_LIMIT after 250 ms
		t.Cleanup(func() { _ = hold.Close() })
		ignoring := &fakeMapper{id: "fake", name: "Fake Agent", ignore: true}

		for _, tc := range []struct {
			name string
			m    machine
			want string
		}{
			{"two inputs ignored", machine{stdin: held}, "level=warn cmd=notify agent=fake event=done outcome=handed-off code=E_NOTIFY_INPUT"},
			{"a call the mapper drops", machine{mappers: []alert.EventMapper{ignoring}}, "level=warn cmd=notify agent=fake event=done outcome=skipped-ignored code=E_NOTIFY_INPUT"},
			{"no usable player", machine{noPlayer: true}, "level=error cmd=notify agent=fake event=done outcome=silent code=E_NO_PLAYER"},
			{"a background process that can't start", machine{startFails: true}, "level=error cmd=notify agent=fake event=done outcome=failed code=E_PROCESS_START"},
		} {
			got := tc.m.run(t, "notify", "--agent", "fake", "--event", "finish")
			got.silent(t, tc.name)
			if !slices.Equal(got.log, []string{tc.want}) {
				t.Errorf("%s: the log has %q; want one record, %q", tc.name, got.log, tc.want)
			}
		}
	})
}

func TestNotifyRunningAgent(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-10 the Agent that runs the Hook gets the Alert, once, whoever's Hook it is", func(t *testing.T) {
		const payload = `{"hook_event_name":"Stop"}`
		claude := &fakeMapper{id: "claude-code", name: "Claude Code", out: alert.Mapped{Event: alert.EventDone, Session: "claude-session"}}
		grok := &fakeMapper{id: "grok-build", name: "Grok Build", hostVar: "GROK_SESSION_ID", out: alert.Mapped{Event: alert.EventDone}}
		state := t.TempDir()
		start := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
		call := func(agent string, after time.Duration) ran {
			m := machine{
				mappers: []alert.EventMapper{claude, grok},
				vars:    map[string]string{"GROK_SESSION_ID": "s1"},
				stdin:   strings.NewReader(payload),
				state:   state,
				now:     func() time.Time { return start.Add(after) },
			}
			return m.run(t, "notify", "--agent", agent)
		}

		// Grok Build runs Claude Code's Hook and its own for one Event.
		first := call("claude-code", 0)
		second := call("grok-build", 20*time.Millisecond)

		first.silent(t, "Claude Code's Hook")
		second.silent(t, "Grok Build's Hook")
		wantStarted := [][]string{{"_alert", "--agent", "grok-build", "--event", "done"}}
		if started := append(first.started, second.started...); !slices.EqualFunc(started, wantStarted, slices.Equal[[]string]) {
			t.Errorf("the background processes started: %q; want one, %q", started, wantStarted)
		}
		wantLog := []string{
			"level=info cmd=notify agent=grok-build event=done outcome=handed-off code=",
			"level=info cmd=notify agent=grok-build event=done outcome=skipped-cooldown code=",
		}
		if !slices.Equal(second.log, wantLog) { // both runs write the one log of this state folder
			t.Errorf("the log has %q; want %q", second.log, wantLog)
		}
		// Both payloads went to the mapper of the Agent that runs the Hooks: it made them.
		if len(claude.calls) != 0 || len(grok.calls) != 2 || string(grok.calls[0].Payload) != payload {
			t.Errorf("Map was called %d times for claude-code and %d for grok-build; want none and twice, with the payload", len(claude.calls), len(grok.calls))
		}
		// The Cooldown counts for Grok Build's session, not for the one in the payload.
		if got, want := cooldownFiles(t, state), []string{cooldownKey("grok-build", "s1") + ".last"}; !slices.Equal(got, want) {
			t.Errorf("the Cooldown's folder holds %q; want %q, the key of grok-build and s1", got, want)
		}

		// Without --agent, the running Agent's own mapper reads the payload.
		grok.calls = nil
		m := machine{mappers: []alert.EventMapper{claude, grok}, vars: map[string]string{"GROK_SESSION_ID": "s2"}, stdin: strings.NewReader(payload)}
		got := m.run(t, "notify")
		if want := []string{"level=info cmd=notify agent=grok-build event=done outcome=handed-off code="}; len(grok.calls) != 1 || !slices.Equal(got.log, want) {
			t.Errorf("no --agent: Map was called %d times for grok-build, the log has %q; want once and %q", len(grok.calls), got.log, want)
		}

		// A call that the running Agent's mapper says must not alert gives none, whoever's Hook it is.
		grok.ignore = true
		m = machine{mappers: []alert.EventMapper{claude, grok}, vars: map[string]string{"GROK_SESSION_ID": "s3"}, stdin: strings.NewReader(payload)}
		got = m.run(t, "notify", "--agent", "claude-code")
		if want := []string{"level=info cmd=notify agent=grok-build event=done outcome=skipped-ignored code="}; len(got.started) != 0 || !slices.Equal(got.log, want) {
			t.Errorf("an ignored call: %d processes started, the log has %q; want none and %q", len(got.started), got.log, want)
		}
		grok.ignore = false

		// Nobody's environment: the Agent of --agent, and the session its payload names.
		state = t.TempDir()
		m = machine{mappers: []alert.EventMapper{claude, grok}, stdin: strings.NewReader(payload), state: state}
		got = m.run(t, "notify", "--agent", "claude-code")
		if want := []string{"level=info cmd=notify agent=claude-code event=done outcome=handed-off code="}; !slices.Equal(got.log, want) {
			t.Errorf("no running Agent: the log has %q; want %q", got.log, want)
		}
		if got, want := cooldownFiles(t, state), []string{cooldownKey("claude-code", "claude-session") + ".last"}; !slices.Equal(got, want) {
			t.Errorf("no running Agent: the Cooldown's folder holds %q; want %q", got, want)
		}
	})
}

func TestNotifyAgent(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-08 an Agent without a mapper keeps its ID, and a malformed ID is dropped", func(t *testing.T) {
		got := machine{}.run(t, "notify", "--agent", "my-agent")
		got.silent(t, "my-agent")
		if wantArgs := []string{"_alert", "--agent", "my-agent", "--event", "done"}; len(got.started) != 1 || !slices.Equal(got.started[0], wantArgs) {
			t.Errorf("my-agent: the background process was started as %q; want once, as %q", got.started, wantArgs)
		}
		if wantLog := []string{"level=info cmd=notify agent=my-agent event=done outcome=handed-off code="}; !slices.Equal(got.log, wantLog) {
			t.Errorf("my-agent: the log has %q; want %q", got.log, wantLog)
		}

		for _, id := range []string{"Bad Id", "-x", "a--b", "x_y", "é"} {
			got = machine{}.run(t, "notify", "--agent", id, "--event", "error")
			got.silent(t, id)
			wantLog := []string{
				"level=warn cmd=notify agent= event=error outcome=handed-off code=E_NOTIFY_INPUT",
			}
			if !slices.Equal(got.log, wantLog) {
				t.Errorf("--agent %q: the log has %q; want %q", id, got.log, wantLog)
			}
			if wantArgs := []string{"_alert", "--agent", "", "--event", "error"}; len(got.started) != 1 || !slices.Equal(got.started[0], wantArgs) {
				t.Errorf("--agent %q: the background process was started as %q; want %q", id, got.started, wantArgs)
			}
		}

		// What the user reads: the background process that notify starts names the Agent by its
		// ID, and an Alert without an Agent by AgentBell's own name.
		for _, tc := range []struct {
			args  []string
			title string
		}{
			{[]string{"notify", "--agent", "my-agent"}, "my-agent: finished"},
			{[]string{"notify", "--agent", "Bad Id", "--event", "error"}, "AgentBell: error"},
		} {
			var shown []alert.Notification
			var played []string
			m := machine{
				config:    notificationsOn,
				players:   []alert.Player{scriptedPlayer{"pw-play", nil, &played}},
				notifiers: []alert.Notifier{scriptedNotifier{"D-Bus", nil, &shown}},
			}
			got := m.run(t, tc.args...)
			if len(got.started) != 1 {
				t.Fatalf("%q: %d background processes started; want one", tc.args, len(got.started))
			}
			m.run(t, got.started[0]...).silent(t, "the background process")
			if len(shown) != 1 || shown[0].Title != tc.title {
				t.Errorf("%q: the notification shown is %+v; want one titled %q", tc.args, shown, tc.title)
			}
		}
	})
}

func TestNotifyPrivacy(t *testing.T) {
	// e2e/notify_test.go looks through the folders of the real program. This is the part only a
	// mapper can show: the Message it takes from the payload goes on to the Alert, not to the log.
	t.Run("SPEC-Alert-001-AC-41 the Message a mapper takes from the payload stays out of the log", func(t *testing.T) {
		const marker = "SECRET-PAYLOAD-123"
		fake := &fakeMapper{id: "fake", name: "Fake Agent", out: alert.Mapped{Event: alert.EventWaiting, Session: "s-1", Message: marker + " needs you"}}
		m := machine{
			mappers: []alert.EventMapper{fake},
			stdin:   strings.NewReader(`{"prompt":"` + marker + `","cwd":"/work/` + marker + `","message":"` + marker + ` needs you"}`),
		}

		got := m.run(t, "notify", "--agent", "fake", "--verbose")

		got.silent(t, "notify --verbose")
		if len(got.started) != 1 || len(got.log) != 1 || strings.Contains(strings.Join(got.log, " "), marker) {
			t.Errorf("%d processes started, the log has %q; want one Alert and one record, without the payload's marker", len(got.started), got.log)
		}
	})
}

func TestNotifyArgs(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-16 NotifyArgs is the command line a Hook runs, and notify understands it", func(t *testing.T) {
		for _, tc := range []struct {
			event alert.Event
			want  []string
		}{
			{"", []string{"notify", "--agent", "codex"}},
			{alert.EventWaiting, []string{"notify", "--agent", "codex", "--event", "waiting"}},
		} {
			args := alert.NotifyArgs("codex", tc.event)
			if !slices.Equal(args, tc.want) {
				t.Fatalf("NotifyArgs(codex, %q) = %q; want %q", tc.event, args, tc.want)
			}

			codex := &fakeMapper{id: "codex", name: "Codex", out: alert.Mapped{Event: alert.EventDone}}
			got := machine{mappers: []alert.EventMapper{codex}}.run(t, args...)
			got.silent(t, strings.Join(args, " "))
			if len(codex.calls) != 1 || codex.calls[0].Event != tc.event {
				t.Errorf("%q: the codex mapper got %d calls; want one, with Event %q", args, len(codex.calls), tc.event)
			}
			if wantArgs := []string{"_alert", "--agent", "codex", "--event", "done"}; len(got.started) != 1 || !slices.Equal(got.started[0], wantArgs) {
				t.Errorf("%q: the background process was started as %q; want once, as %q", args, got.started, wantArgs)
			}
		}
	})
}

// payloads lists the payloads m's Map was given, for a failure message.
func payloads(m *fakeMapper) []string {
	var all []string
	for _, in := range m.calls {
		all = append(all, string(in.Payload))
	}
	return all
}

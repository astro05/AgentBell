// SPDX-License-Identifier: MIT

package phone_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/config"
	"github.com/astro05/AgentBell/internal/phone"
	"github.com/astro05/AgentBell/internal/platform"
)

// The three steps, as every place that shows the full name has them (§3.1).
var steps = []string{
	"1. Install the ntfy app on your phone (Android or iPhone).",
	"2. In the app, tap + and type this name.",
	"3. Keep the name to yourself: anyone who knows it can read and send your alerts.",
}

// request is one call of the stand-in Do.
type request struct {
	method, url, agent string
	body               []byte
}

// machine is a computer AgentBell runs on, as far as Phone alerts can tell (entry point E2).
type machine struct {
	dir      string                           // holds the config file and the state folder; "": one of this test's own
	noMAC    bool                             // no MAC address can be read
	random   func(p []byte) error             // nil: a different set of bytes each time
	do       func() (int, error)              // what the server answers; nil: 200
	dialog   phone.Dialog                     // nil: no window can be shown
	terminal platform.TerminalMode            // a person answers; TerminalNone: nobody
	stdin    string                           // what the person types
	at       time.Time                        // the clock; zero: 2026-12-22T10:00:00Z
	extra    func(p *phone.Phone) cli.Command // a command of the test's own beside `phone`; nil: none

	randoms   int       // how often random bytes were asked for
	requests  []request // what Do got
	clipboard string
}

// ran is what one command did, as far as anyone outside can tell.
type ran struct {
	exit           int
	stdout, stderr string
}

func (m *machine) folder(t *testing.T) string {
	t.Helper()
	if m.dir == "" {
		m.dir = t.TempDir()
	}
	return m.dir
}

func (m *machine) configFile(t *testing.T) string {
	t.Helper()
	return filepath.Join(m.folder(t), "config.json")
}

// write makes text the config file.
func (m *machine) write(t *testing.T, text string) {
	t.Helper()
	if err := os.WriteFile(m.configFile(t), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// file is the config file's text; "" when there is none.
func (m *machine) file(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(m.configFile(t))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

// setting is the value of key in the config file, as the program reads it; the Channel name in
// full.
func (m *machine) setting(t *testing.T, key string) string {
	t.Helper()
	c, problems := config.Load(m.configFile(t))
	if len(problems) > 0 {
		t.Fatalf("config problems: %v", problems)
	}
	if key == "phone.channel" {
		return c.Phone.Channel
	}
	value, err := config.Get(c, key)
	if err != nil {
		t.Fatalf("no setting %s: %v", key, err)
	}
	return fmt.Sprint(value)
}

// log is the log file's text.
func (m *machine) log(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(m.folder(t), "agentbell", "agentbell.log"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

func (m *machine) deps() phone.Deps {
	return phone.Deps{
		MAC: func() []byte {
			if m.noMAC {
				return nil
			}
			return exampleMAC
		},
		Random: func(p []byte) error {
			m.randoms++
			if m.random != nil {
				return m.random(p)
			}
			for i := range p {
				p[i] = byte(m.randoms)
			}
			return nil
		},
		Do: func(_ context.Context, method, url string, body []byte, agent string) (int, error) {
			m.requests = append(m.requests, request{method, url, agent, body})
			if m.do != nil {
				return m.do()
			}
			return 200, nil
		},
		Dialog: func(cli.Env) (phone.Dialog, error) {
			if m.dialog == nil {
				return nil, errors.New("no window here")
			}
			return m.dialog, nil
		},
		Copy: func(_ context.Context, text string) error {
			m.clipboard = text
			return nil
		},
	}
}

// run runs `agentbell <args>` on m.
func (m *machine) run(t *testing.T, args ...string) ran {
	t.Helper()
	dir, file := m.folder(t), m.configFile(t)
	at := m.at
	if at.IsZero() {
		at = exampleAt
	}
	var stdout, stderr bytes.Buffer
	p := phone.New(m.deps())
	commands := p.Commands()
	if m.extra != nil {
		commands = append(commands, m.extra(p))
	}
	exit := cli.Run(context.Background(), commands, args, cli.Env{
		Stdin:    strings.NewReader(m.stdin),
		Stdout:   &stdout,
		Stderr:   &stderr,
		Terminal: m.terminal,
		Now:      func() time.Time { return at },
		Console:  func(io.Writer) (int, bool) { return 0, false },
		Build:    cli.BuildInfo{Version: "9.9.9"},
		Getenv: func(name string) string {
			switch name {
			case "XDG_STATE_HOME", "XDG_CACHE_HOME", "LOCALAPPDATA":
				return dir
			case "AGENTBELL_CONFIG":
				return file
			}
			return ""
		},
	})
	return ran{exit, stdout.String(), stderr.String()}
}

// message is the JSON an ntfy server got.
type message struct {
	Topic    string `json:"topic"`
	Title    string `json:"title"`
	Message  string `json:"message"`
	Priority int    `json:"priority"`
}

func sent(t *testing.T, r request) message {
	t.Helper()
	var got message
	if err := json.Unmarshal(r.body, &got); err != nil {
		t.Fatalf("the request's body %q: %v", r.body, err)
	}
	return got
}

// has fails the test for each of wants that text doesn't hold.
func has(t *testing.T, what, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s has no %q:\n%s", what, want, text)
		}
	}
}

func TestPhoneShow(t *testing.T) {
	t.Run("SPEC-Alert-002-AC-04 phone makes the name once, stores it and shows it with the steps", func(t *testing.T) {
		m := &machine{}
		first := m.run(t, "phone")
		if first.exit != 0 || first.stderr != "" {
			t.Fatalf("phone: exit %d, stderr %q", first.exit, first.stderr)
		}
		name := m.setting(t, "phone.channel")
		if !shape.MatchString(name) {
			t.Fatalf("stored name %q", name)
		}
		has(t, "stdout", first.stdout, append([]string{name, "Phone alerts are off", "agentbell phone on"}, steps...)...)
		if strings.Contains(m.file(t), "enabled") {
			t.Errorf("phone wrote phone.enabled:\n%s", m.file(t))
		}
		if len(m.requests) != 0 {
			t.Errorf("phone sent %d requests", len(m.requests))
		}

		asked := m.randoms
		second := m.run(t, "phone")
		if second.stdout != first.stdout {
			t.Errorf("the second run prints something else:\n%s\nfirst:\n%s", second.stdout, first.stdout)
		}
		if m.randoms != asked {
			t.Errorf("the second run asked for random bytes %d times", m.randoms-asked)
		}

		// A file with a setting and a comment keeps both as they are.
		kept := &machine{}
		kept.write(t, "{\n  // the sound I like\n  \"sound\": { \"default\": \"bell\" }\n}\n")
		if got := kept.run(t, "phone"); got.exit != 0 {
			t.Fatalf("phone with a config file: exit %d, stderr %q", got.exit, got.stderr)
		}
		has(t, "the config file", kept.file(t), "  // the sound I like\n  \"sound\": { \"default\": \"bell\" }", `"channel": "`+kept.setting(t, "phone.channel")+`"`)
	})

	t.Run("SPEC-Alert-002-AC-05 phone --json is the one document, and goes with phone alone", func(t *testing.T) {
		m := &machine{}
		m.write(t, `{"phone": {"enabled": true, "channel": "ab-7f3k-9q2x-w4m8", "events": {"done": true}}}`)
		got := m.run(t, "phone", "--json")
		want := `{"schemaVersion":1,"enabled":true,"channel":"ab-7f3k-9q2x-w4m8","server":"https://ntfy.sh","events":{"done":true,"waiting":true,"error":true},"showProject":true}` + "\n"
		if got.exit != 0 || got.stdout != want {
			t.Errorf("phone --json: exit %d\n got %s\nwant %s", got.exit, got.stdout, want)
		}
		for _, args := range [][]string{{"phone", "on", "--json"}, {"phone", "--no-test"}, {"phone", "off", "--yes"}, {"phone", "test", "--on"}, {"phone", "--json", "--pause"}} {
			if got := m.run(t, args...); got.exit != 2 || !strings.Contains(got.stderr, "(E_USAGE)") || got.stdout != "" {
				t.Errorf("%v: exit %d, stdout %q, stderr %q; want E_USAGE, exit 2", args, got.exit, got.stdout, got.stderr)
			}
		}
		if len(m.requests) != 0 {
			t.Errorf("%d requests were sent", len(m.requests))
		}
	})

	t.Run("SPEC-Alert-002-AC-08 a config file that can't be written, and arguments it doesn't know", func(t *testing.T) {
		m := &machine{}
		// The folder config.Set makes its temporary file in the place of.
		if err := os.Mkdir(fmt.Sprintf("%s.tmp-%d", m.configFile(t), os.Getpid()), 0o700); err != nil {
			t.Fatal(err)
		}
		got := m.run(t, "phone")
		if got.exit != 1 || !strings.Contains(got.stderr, "(E_CONFIG_WRITE)") {
			t.Errorf("phone: exit %d, stderr %q; want E_CONFIG_WRITE, exit 1", got.exit, got.stderr)
		}
		if strings.Contains(got.stdout, "ab-") {
			t.Errorf("a name that isn't stored was shown:\n%s", got.stdout)
		}

		for typed, suggested := range map[string]string{"bogus": "", "of": `"off"`, "regenrate": `"regenerate"`} {
			got := (&machine{}).run(t, "phone", typed)
			if got.exit != 2 || !strings.Contains(got.stderr, "(E_USAGE)") || !strings.Contains(got.stderr, suggested) {
				t.Errorf("phone %s: exit %d, stderr %q; want E_USAGE naming %s", typed, got.exit, got.stderr, suggested)
			}
		}
		if got := (&machine{}).run(t, "phone", "on", "off"); got.exit != 2 {
			t.Errorf("phone on off: exit %d; want 2", got.exit)
		}
	})
}

func TestPhoneRegenerate(t *testing.T) {
	// The random bytes that give the old name at the test's time, then others.
	oldFirst := func() func(p []byte) error {
		calls := 0
		return func(p []byte) error {
			calls++
			copy(p, exampleRandom())
			if calls > 1 {
				p[0] = byte(calls)
			}
			return nil
		}
	}
	old := phone.NewChannel(exampleMAC, exampleRandom(), exampleAt)
	stored := `{"phone": {"channel": "` + old + `"}}`

	t.Run("SPEC-Alert-002-AC-06 regenerate --yes stores a name that differs, and shows only the new one", func(t *testing.T) {
		m := &machine{random: oldFirst()}
		m.write(t, stored)
		got := m.run(t, "phone", "regenerate", "--yes")
		fresh := m.setting(t, "phone.channel")
		if got.exit != 0 || fresh == old || !shape.MatchString(fresh) {
			t.Fatalf("regenerate --yes: exit %d, stderr %q, stored %q (old %q)", got.exit, got.stderr, fresh, old)
		}
		if m.randoms != 2 {
			t.Errorf("random bytes were asked for %d times; want 2 (the first name was the old one)", m.randoms)
		}
		has(t, "stdout", got.stdout, append([]string{fresh, "Subscribe to the new name on your phone; the old one is no longer used."}, steps...)...)
		if strings.Contains(got.stdout+got.stderr, old) {
			t.Errorf("the old name is in the output:\n%s%s", got.stdout, got.stderr)
		}
	})

	t.Run("SPEC-Alert-002-AC-07 regenerate asks first, and needs a terminal or --yes", func(t *testing.T) {
		m := &machine{random: oldFirst()}
		m.write(t, stored)
		got := m.run(t, "phone", "regenerate")
		if got.exit != 2 || !strings.Contains(got.stderr, "(E_NEEDS_TERMINAL)") || !strings.Contains(got.stderr, "--yes") {
			t.Errorf("without a terminal: exit %d, stderr %q; want E_NEEDS_TERMINAL naming --yes", got.exit, got.stderr)
		}
		if name := m.setting(t, "phone.channel"); name != old {
			t.Errorf("without a terminal the name became %q", name)
		}

		m.terminal, m.stdin = platform.TerminalLine, "n\n"
		got = m.run(t, "phone", "regenerate")
		if got.exit != 0 || !strings.Contains(got.stdout, "Kept the Channel name.") {
			t.Errorf("answered n: exit %d, stdout %q", got.exit, got.stdout)
		}
		has(t, "the question", got.stderr, "The phone stops getting alerts until you subscribe to the new name. Make a new Channel name?")
		if name := m.setting(t, "phone.channel"); name != old {
			t.Errorf("answered n, the name became %q", name)
		}

		m.stdin = "y\n"
		got = m.run(t, "phone", "regenerate")
		if name := m.setting(t, "phone.channel"); got.exit != 0 || name == old || !shape.MatchString(name) {
			t.Errorf("answered y: exit %d, stored %q", got.exit, name)
		}
	})
}

func TestPhoneOnOff(t *testing.T) {
	t.Run("SPEC-Alert-002-AC-12 phone on without a terminal sends the test at once; --no-test sends nothing", func(t *testing.T) {
		m := &machine{}
		got := m.run(t, "phone", "on")
		name := m.setting(t, "phone.channel")
		if got.exit != 0 || !shape.MatchString(name) || m.setting(t, "phone.enabled") != "true" {
			t.Fatalf("phone on: exit %d, stderr %q, file:\n%s", got.exit, got.stderr, m.file(t))
		}
		if len(m.requests) != 1 {
			t.Fatalf("%d requests; want 1", len(m.requests))
		}
		r := m.requests[0]
		if want := (message{name, "AgentBell: test", "If you can read this, phone alerts work.", 3}); sent(t, r) != want {
			t.Errorf("the test message: %+v; want %+v", sent(t, r), want)
		}
		if r.method != "POST" || r.url != "https://ntfy.sh/" || r.agent != "agentbell/9.9.9" {
			t.Errorf("the request: %s %s as %s", r.method, r.url, r.agent)
		}
		has(t, "stdout", got.stdout, append([]string{name, "A test alert was sent", "Phone alerts are on."}, steps...)...)
		if got.stderr != "" {
			t.Errorf("without a terminal something was asked: %q", got.stderr)
		}

		// EC-10: the same when Phone alerts are on already.
		if again := m.run(t, "phone", "on"); again.exit != 0 || len(m.requests) != 2 || m.setting(t, "phone.channel") != name {
			t.Errorf("phone on again: exit %d, %d requests, name %q", again.exit, len(m.requests), m.setting(t, "phone.channel"))
		}

		fresh := &machine{}
		got = fresh.run(t, "phone", "on", "--no-test")
		if got.exit != 0 || !shape.MatchString(fresh.setting(t, "phone.channel")) || fresh.setting(t, "phone.enabled") != "true" {
			t.Errorf("phone on --no-test: exit %d, file:\n%s", got.exit, fresh.file(t))
		}
		if len(fresh.requests) != 0 {
			t.Errorf("--no-test sent %d requests", len(fresh.requests))
		}
		has(t, "stdout", got.stdout, "Phone alerts are on.", "agentbell phone test")
	})

	t.Run("SPEC-Alert-002-AC-13 phone on with a person asks before the test and after it", func(t *testing.T) {
		m := &machine{terminal: platform.TerminalLine, stdin: "y\ny\n"}
		got := m.run(t, "phone", "on")
		name := m.setting(t, "phone.channel")
		if got.exit != 0 || len(m.requests) != 1 || !strings.HasSuffix(got.stdout, "Phone alerts are on.\n") {
			t.Errorf("y, y: exit %d, %d requests, stdout:\n%s", got.exit, len(m.requests), got.stdout)
		}
		has(t, "the questions", got.stderr, "Is the ntfy app subscribed to "+name+"? Send a test alert now?", "Did the test alert arrive on your phone?")

		m = &machine{terminal: platform.TerminalLine, stdin: "y\nn\n"}
		got = m.run(t, "phone", "on")
		if got.exit != 0 || len(m.requests) != 1 || m.setting(t, "phone.enabled") != "true" {
			t.Errorf("y, n: exit %d, %d requests", got.exit, len(m.requests))
		}
		has(t, "the hints", got.stdout, "the name in the ntfy app is exactly "+m.setting(t, "phone.channel"),
			"notifications are allowed for the ntfy app", "agentbell doctor")

		m = &machine{terminal: platform.TerminalLine, stdin: "n\n"}
		got = m.run(t, "phone", "on")
		if got.exit != 0 || len(m.requests) != 0 || m.setting(t, "phone.enabled") != "true" {
			t.Errorf("n: exit %d, %d requests", got.exit, len(m.requests))
		}
		has(t, "stdout", got.stdout, "Phone alerts are on.", "agentbell phone test")
	})

	t.Run("SPEC-Alert-002-AC-24 TurnOn makes the name and turns them on, sending and printing nothing", func(t *testing.T) {
		// What the First setup calls (SPEC-Setup-001 D28), reached here through a command of the test's own.
		turnOn := func(p *phone.Phone) cli.Command {
			return cli.Command{Name: "turn-on", Run: func(_ context.Context, env cli.Env, _ []string) error { return p.TurnOn(env) }}
		}
		m := &machine{extra: turnOn}
		got := m.run(t, "turn-on")
		name := m.setting(t, "phone.channel")
		if got.exit != 0 || got.stdout != "" || got.stderr != "" || len(m.requests) != 0 {
			t.Errorf("TurnOn: exit %d, stdout %q, stderr %q, %d requests; want 0, nothing, nothing, 0", got.exit, got.stdout, got.stderr, len(m.requests))
		}
		if !shape.MatchString(name) || m.setting(t, "phone.enabled") != "true" {
			t.Errorf("after TurnOn:\n%s", m.file(t))
		}

		// A name there already is kept.
		kept := &machine{extra: turnOn}
		kept.write(t, `{"phone": {"channel": "ab-7f3k-9q2x-w4m8"}}`)
		if got := kept.run(t, "turn-on"); got.exit != 0 || kept.setting(t, "phone.channel") != "ab-7f3k-9q2x-w4m8" || kept.setting(t, "phone.enabled") != "true" || kept.randoms != 0 {
			t.Errorf("TurnOn with a name: exit %d, %d random reads, file:\n%s", got.exit, kept.randoms, kept.file(t))
		}
	})

	t.Run("SPEC-Alert-002-AC-14 phone off turns them off and keeps the name", func(t *testing.T) {
		m := &machine{}
		m.write(t, `{"phone": {"enabled": true, "channel": "ab-7f3k-9q2x-w4m8"}}`)
		if got := m.run(t, "phone", "off"); got.exit != 0 {
			t.Fatalf("phone off: exit %d, stderr %q", got.exit, got.stderr)
		}
		if m.setting(t, "phone.enabled") != "false" || m.setting(t, "phone.channel") != "ab-7f3k-9q2x-w4m8" {
			t.Errorf("after phone off:\n%s", m.file(t))
		}
		has(t, "phone", m.run(t, "phone").stdout, "Phone alerts are off", "ab-7f3k-9q2x-w4m8")
		if len(m.requests) != 0 {
			t.Errorf("%d requests were sent", len(m.requests))
		}

		// Q1: off on a machine without a name makes none.
		bare := &machine{}
		if got := bare.run(t, "phone", "off"); got.exit != 0 || bare.setting(t, "phone.channel") != "" {
			t.Errorf("phone off without a name: exit %d, file:\n%s", got.exit, bare.file(t))
		}
	})

	t.Run("SPEC-Alert-002-AC-15 phone test says what happened, and never the full name where it gets pasted", func(t *testing.T) {
		const name = "ab-7f3k-9q2x-w4m8"
		m := &machine{}
		m.write(t, `{"phone": {"enabled": true, "channel": "`+name+`"}}`)
		got := m.run(t, "phone", "test")
		if got.exit != 0 || !strings.Contains(got.stdout, "A test alert was sent to ab-7f3k-••••-••••.") || strings.Contains(got.stdout, name) {
			t.Errorf("phone test: exit %d, stdout %q", got.exit, got.stdout)
		}

		m.do = func() (int, error) { return 0, context.DeadlineExceeded }
		got = m.run(t, "phone", "test")
		if got.exit != 1 || !strings.Contains(got.stderr, "the test alert could not be sent: ntfy.sh didn't answer in time (E_PHONE_SEND)") {
			t.Errorf("a timeout: exit %d, stderr %q", got.exit, got.stderr)
		}
		m.do = func() (int, error) { return 429, nil }
		rate := m.run(t, "phone", "test")
		if rate.exit != 1 || !strings.Contains(rate.stderr, "(E_PHONE_RATE)") || !strings.Contains(rate.stderr, "250 a day") {
			t.Errorf("a 429: exit %d, stderr %q", rate.exit, rate.stderr)
		}
		m.do = func() (int, error) { return 0, errors.New("dial tcp: lookup ntfy.sh: no such host") }
		gone := m.run(t, "phone", "test")
		if gone.exit != 1 || !strings.Contains(gone.stderr, "(E_PHONE_SEND)") {
			t.Errorf("no network: exit %d, stderr %q", gone.exit, gone.stderr)
		}
		for what, text := range map[string]string{"stderr": got.stderr + rate.stderr + gone.stderr, "the log": m.log(t)} {
			if strings.Contains(text, name) || strings.Contains(text, "9q2x") {
				t.Errorf("%s holds the Channel name:\n%s", what, text)
			}
		}
		has(t, "the log", m.log(t), "cmd=phone", "code=E_PHONE_SEND", "code=E_PHONE_RATE")

		// Q2: a test that fails doesn't undo phone on.
		failing := &machine{do: func() (int, error) { return 0, context.DeadlineExceeded }}
		if got := failing.run(t, "phone", "on"); got.exit != 1 || !strings.Contains(got.stderr, "(E_PHONE_SEND)") {
			t.Errorf("phone on with a failing send: exit %d, stderr %q", got.exit, got.stderr)
		}
		if failing.setting(t, "phone.enabled") != "true" {
			t.Errorf("a failed test turned Phone alerts off:\n%s", failing.file(t))
		}
	})
}

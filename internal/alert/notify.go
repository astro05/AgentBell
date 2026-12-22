// SPDX-License-Identifier: MIT

package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"os"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
)

// The limits on the payload an Agent sends on stdin (SPEC-Alert-001 §3.2).
const (
	payloadWait  = 250 * time.Millisecond
	payloadLimit = 1 << 20 // 1 MiB
)

// notifyCommand is the command every Hook runs. It is Silent: whatever it is given, it prints
// nothing and exits 0 (INV-01).
func (a *Alerter) notifyCommand() cli.Command {
	var agent, event string
	return cli.Command{
		Name:    "notify",
		Group:   cli.GroupAlerts,
		Summary: "Give an Alert (the command an Agent's Hook runs)",
		Usage: `Usage: agentbell notify [--agent <id>] [--event running|done|waiting|error] [<payload-json>]

Gives an Alert for an Agent's Event. An Agent's Hook runs this command; it prints nothing
and always exits 0. What it did is in the log.

Flags:
  --agent <id>     the Agent the Hook belongs to, e.g. claude-code
  --event <event>  running, done, waiting or error; default: what the Agent's payload says,
                   else done. running gives no Alert: it only records that the Agent started
                   working, for the tray

The Agent's JSON payload is read from stdin, or taken from the last argument.
`,
		Flags: func(fs *flag.FlagSet) {
			fs.StringVar(&agent, "agent", "", "")
			fs.StringVar(&event, "event", "", "")
		},
		Silent: true,
		Run: func(_ context.Context, env cli.Env, args []string) error {
			a.notify(env, agent, event, args)
			return nil
		},
	}
}

// notify resolves one hook call into a Request (SPEC-Alert-001 §3.1 "How notify resolves one
// call") and hands it to Dispatch.
func (a *Alerter) notify(env cli.Env, agent, event string, args []string) {
	started := env.Now()
	// An input that can't be used is ignored, and the Alert goes ahead without it (D11). The
	// log record has one code: of several such inputs, the first one found.
	ignored := ""
	ignore := func(code string) {
		if ignored == "" {
			ignored = code
		}
	}
	if agent != "" && !validAgentID(agent) {
		agent = "" // e.g. --agent "Bad Id": the Alert has no Agent
		ignore(codeNotifyInput)
	}
	in := HookInput{Getenv: env.Getenv}
	if e, ok := ParseEvent(event); ok {
		in.Event = e
	} else if event != "" {
		ignore(codeNotifyInput) // e.g. --event finish: treated as absent
	}

	// The payload: the last argument if it is a JSON object (Codex's older style), else stdin.
	if n := len(args); n > 0 && isJSONObject([]byte(args[n-1])) {
		in.Payload, args = []byte(args[n-1]), args[:n-1]
	}
	if len(args) > 0 {
		ignore(codeNotifyInput) // an argument notify can't use
	}
	if in.Payload == nil {
		payload, code := readPayload(env.Stdin)
		if in.Payload = payload; code != "" {
			ignore(code)
		}
	}

	// The Agent that runs the Hook gets the Alert, whoever's Hook it is (D3): Grok Build runs
	// Claude Code's Hooks as well as its own. Its mapper reads the payload too: the running Agent
	// made it, in its own format, and only its mapper knows which of its calls are no Event (a
	// turn the user aborted, a session closing). The Hook still names the Event.
	running, session := a.running(env.Getenv)
	from := running
	if from == nil {
		from = a.mapper(agent)
	}
	r := Request{Agent: agent, Event: in.Event}
	if running != nil {
		r.Agent = running.AgentID()
	}
	if r.Event == "" {
		r.Event = EventDone // what an Alert is about when nothing says otherwise
	}
	if from != nil {
		mapped, ok := from.Map(in)
		if !ok {
			logOutcome(env, cmdNotify, r, string(OutcomeSkippedIgnored), ignored, started)
			return
		}
		r.Event, r.Session, r.Message, r.Folder = mapped.Event, mapped.Session, mapped.Message, mapped.Folder
	}
	if session != "" {
		r.Session = session
	}
	a.give(env, r, ignored, started)
}

// running returns the mapper of the Agent whose environment this is, the first in registration
// order, and the session that environment names; nil when no Agent's environment shows.
func (a *Alerter) running(getenv func(string) string) (EventMapper, string) {
	for _, m := range a.deps.Mappers {
		if isHost, session := m.Host(getenv); isHost {
			return m, session
		}
	}
	return nil, ""
}

// readPayload reads the Agent's JSON from stdin: nil when there is none, and nil with a code
// when what is there can't be used. It never holds notify longer than payloadWait (INV-02).
func readPayload(stdin io.Reader) (payload []byte, code string) {
	if f, ok := stdin.(*os.File); ok && !isPipe(f) {
		return nil, "" // a terminal, the null device or a file: typed by hand, not a Hook (EC-01)
	}
	read := make(chan []byte, 1)
	go func() {
		b, _ := io.ReadAll(io.LimitReader(stdin, payloadLimit+1))
		read <- b
	}()
	var b []byte
	select {
	case b = <-read:
	case <-time.After(payloadWait):
		// The Agent keeps stdin open. The reader is left behind: notify is about to exit.
		return nil, codePayloadLimit
	}
	switch {
	case len(b) > payloadLimit:
		return nil, codePayloadLimit
	case len(bytes.TrimSpace(b)) == 0:
		return nil, ""
	case !isJSONObject(b):
		return nil, codeNotifyInput
	}
	return b, ""
}

// isPipe reports whether f is a pipe or a socket: how an Agent connects a Hook's stdin (Agents
// built on Node.js use a socket pair on Linux and macOS).
func isPipe(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&(os.ModeNamedPipe|os.ModeSocket) != 0
}

// isJSONObject reports whether b is one valid JSON document whose top level is an object.
func isJSONObject(b []byte) bool {
	return bytes.HasPrefix(bytes.TrimSpace(b), []byte("{")) && json.Valid(b)
}

// validAgentID reports whether id is an Agent ID: kebab-case, ^[a-z0-9]+(-[a-z0-9]+)*$.
func validAgentID(id string) bool {
	dash := true // a dash can't come first, last, or after another
	for _, c := range []byte(id) {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			dash = false
		case c == '-' && !dash:
			dash = true
		default:
			return false
		}
	}
	return !dash
}

// mapper returns the EventMapper of the Agent called id; nil when there is none.
func (a *Alerter) mapper(id string) EventMapper {
	for _, m := range a.deps.Mappers {
		if m.AgentID() == id {
			return m
		}
	}
	return nil
}

// NotifyArgs is the argument list, after the program, of the command a Hook runs:
// NotifyArgs("codex", "") = ["notify", "--agent", "codex"];
// NotifyArgs("codex", EventWaiting) = ["notify", "--agent", "codex", "--event", "waiting"].
// It is a contract with the Hooks already written into Agents' files (SPEC-Alert-001 §3.4).
func NotifyArgs(agentID string, e Event) []string {
	args := []string{cmdNotify, "--agent", agentID}
	if e != "" {
		args = append(args, "--event", string(e))
	}
	return args
}

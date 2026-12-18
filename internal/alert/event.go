// SPDX-License-Identifier: MIT

package alert

import "github.com/astro05/AgentBell/internal/platform"

// Event is the reason for an Alert.
type Event string

// The Events an Agent can reach.
const (
	EventDone    Event = "done"    // the Agent finished its turn
	EventWaiting Event = "waiting" // it needs the user's input or permission
	EventError   Event = "error"   // it stopped on an error
	EventRunning Event = "running" // it started working; gives no Alert, only the Session state (D18)
)

// ParseEvent returns the Event named s: exact, lower case.
func ParseEvent(s string) (Event, bool) {
	switch e := Event(s); e {
	case EventDone, EventWaiting, EventError, EventRunning:
		return e, true
	}
	return "", false
}

// EventMapper is one Agent's part in an Alert: it turns that Agent's hook call into an Event.
// Each Integration implements it (SPEC-Integrations-001); cmd/agentbell passes the list in.
type EventMapper interface {
	AgentID() string   // kebab-case, ^[a-z0-9]+(-[a-z0-9]+)*$, e.g. "claude-code"
	AgentName() string // display name, e.g. "Claude Code"
	// Host reports whether the environment shows that this Agent is the one running the current
	// hook (e.g. GROK_SESSION_ID is set), and the session id the environment carries, if any.
	// An Agent that sets no such variable returns false, "".
	Host(getenv func(string) string) (isHost bool, session string)
	// Map turns one hook call into an Alert. ok=false: this call must not alert (e.g. a
	// kind of notification of the Agent's own that AgentBell doesn't alert on). Map must not block or do I/O.
	Map(in HookInput) (out Mapped, ok bool)
}

// HookInput is what one hook call brought.
type HookInput struct {
	Event   Event  // from --event; "" when absent or invalid
	Payload []byte // the Agent's JSON (stdin, or the last argument); nil when absent, invalid or over the limits
	Getenv  func(string) string
}

// Mapped is the Alert an EventMapper makes of a hook call.
type Mapped struct {
	Event   Event  // required: running, done, waiting or error
	Session string // the Agent's session id, or ""
	Message string // waiting only: the Agent's own short text, or ""
	Folder  string // the working folder the payload names, as given, or ""; used only when absolute (Origin)
}

// Request is one Alert to give: what notify, or the Wrapper, hands to Dispatch.
type Request struct {
	Agent   string // AgentID or ""
	Event   Event
	Session string         // "" if unknown
	Message string         // waiting only; "" if none
	Folder  string         // the Agent's working folder, absolute; "" or a relative path: the folder the caller runs in (Origin)
	Process *platform.Proc // the Agent process when the caller knows it (the Wrapper: its child); nil: Dispatch finds it (D21)
}

// Outcome is what Dispatch did with a Request; it is also the outcome in the log.
type Outcome string

// The outcomes of the foreground.
const (
	OutcomeSkippedCooldown  Outcome = "skipped-cooldown"  // an Alert for the same Agent and session within cooldownSeconds
	OutcomeSkippedDuplicate Outcome = "skipped-duplicate" // a twin call holds the Cooldown's lock
	OutcomeHandedOff        Outcome = "handed-off"        // background process started
	OutcomeBell             Outcome = "bell"              // no usable player: terminal bell rung; nothing else to do
	OutcomeSilent           Outcome = "silent"            // no usable player and no terminal (E_NO_PLAYER); nothing else to do
	OutcomeSkippedEventOff  Outcome = "skipped-event-off" // events.<event> is false
	OutcomeSkippedMuted     Outcome = "skipped-muted"     // agents.<agent>.muted is true
	OutcomeSkippedDisabled  Outcome = "skipped-disabled"  // sound and desktop notification both off
	OutcomeSkippedIgnored   Outcome = "skipped-ignored"   // EventMapper.Map returned ok=false
	OutcomeFailed           Outcome = "failed"            // the background process couldn't start (E_PROCESS_START)
	OutcomeRecorded         Outcome = "recorded"          // a running Event: Session state written, nothing else (D18)
)

// SPDX-License-Identifier: MIT

package phone

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/config"
)

// The outcomes of a Phone alert, as the log has them, and the codes of one that failed
// (SPEC-Alert-002 §4.2).
const (
	OutcomeSent   = "phone-sent"
	OutcomeFailed = "phone-failed"

	CodeSend   = "E_PHONE_SEND"   // no answer from the server
	CodeRate   = "E_PHONE_RATE"   // the server takes no more messages for now
	CodeServer = "E_PHONE_SERVER" // the server refused the message
)

// sendWait is how long a send may take: less than the 5 s of the background alert process.
const sendWait = 4 * time.Second

// The HTTP statuses that decide a send's code.
const (
	statusOK       = 200
	statusMultiple = 300
	statusTooMany  = 429
)

// publish is the JSON an ntfy server takes at its root URL.
type publish struct {
	Topic    string `json:"topic"`
	Title    string `json:"title"`
	Message  string `json:"message"`
	Priority int    `json:"priority"`
}

// failure is a send that failed: its code, and the reason in AgentBell's own words. Neither
// holds the Channel name.
type failure struct {
	code   string
	reason string
}

func (f *failure) Error() string { return f.reason + " (" + f.code + ")" }

// Alert sends one Phone alert with env.Config's server, Channel name and showProject, and
// reports OutcomeSent, or OutcomeFailed with a code. It decides nothing: the caller has checked
// Config.PhoneWants. It never panics, sends one request and never a second, and returns by the
// earlier of sendWait and ctx.
func (p *Phone) Alert(ctx context.Context, env cli.Env, kind Kind, agent, project string) (outcome, code string) {
	if err := p.send(ctx, env, env.Config.Phone.Channel, kind, agent, project); err != nil {
		return OutcomeFailed, err.code
	}
	return OutcomeSent, ""
}

// send posts one message to channel on the server of env's config.
func (p *Phone) send(ctx context.Context, env cli.Env, channel string, kind Kind, agent, project string) (failed *failure) {
	defer func() {
		if recover() != nil { // INV-05: a mistake here must never stop an Alert
			failed = &failure{CodeSend, "the alert could not be sent"}
		}
	}()
	settings := env.Config.Phone
	if settings.Server == "" {
		return &failure{CodeServer, "phone.server in the config file can't be used"}
	}
	if !settings.ShowProject {
		project = ""
	}
	message := publish{Topic: channel}
	message.Title, message.Message, message.Priority = Message(kind, agent, project)
	body, err := json.Marshal(message)
	if err != nil {
		return &failure{CodeSend, "the alert could not be written"}
	}
	ctx, cancel := context.WithTimeout(ctx, p.wait)
	defer cancel()
	status, err := p.deps.Do(ctx, "POST", settings.Server+"/", body, userAgent(env))
	return outcomeOf(status, err, settings.Server)
}

// outcomeOf turns the answer to a request into nil, or the failure it means (D4).
func outcomeOf(status int, err error, server string) *failure {
	switch {
	case err != nil:
		return &failure{CodeSend, unreachable(server, err)}
	case status >= statusOK && status < statusMultiple:
		return nil
	case status == statusTooMany:
		reason := "the server is taking no more messages for now"
		if server == config.DefaultPhoneServer {
			reason += ": ntfy.sh allows 250 a day"
		}
		return &failure{CodeRate, reason}
	}
	return &failure{CodeServer, fmt.Sprintf("the server answered %d", status)}
}

// unreachable says, in AgentBell's words, that server gave no answer, with the reason the
// network gave. A request's own error names its URL: only what is inside it is kept.
func unreachable(server string, err error) string {
	host := server
	if u, parseErr := url.Parse(server); parseErr == nil && u.Host != "" {
		host = u.Host
	}
	var timeout interface{ Timeout() bool }
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()) {
		return host + " didn't answer in time"
	}
	var wrapped *url.Error
	if errors.As(err, &wrapped) {
		err = wrapped.Err
	}
	return "can't reach " + host + ": " + err.Error()
}

// userAgent names AgentBell to the server.
func userAgent(env cli.Env) string {
	version := env.Build.Version
	if version == "" {
		version = "dev"
	}
	return "agentbell/" + version
}

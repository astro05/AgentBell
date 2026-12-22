// SPDX-License-Identifier: MIT

package phone_test

import (
	"context"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/phone"
)

func TestMessage(t *testing.T) {
	t.Run("SPEC-Alert-002-AC-10 fixed wording around the Agent and the project", func(t *testing.T) {
		long := strings.Repeat("abcdefghij", 6)
		cases := []struct {
			kind           phone.Kind
			agent, project string
			title, body    string
			priority       int
		}{
			{phone.Waiting, "Codex", "my-app", "Codex · my-app: needs your input", "The agent is waiting for your input or permission.", 4},
			{phone.Error, "Codex", "my-app", "Codex · my-app: error", "The agent stopped with an error.", 4},
			{phone.Done, "Codex", "my-app", "Codex · my-app: finished", "The agent finished its turn.", 3},
			{phone.Test, "Codex", "my-app", "AgentBell: test", "If you can read this, phone alerts work.", 3},
			{phone.Done, "Codex", "", "Codex: finished", "The agent finished its turn.", 3},
			{phone.Done, "Codex", long, "Codex · " + long[:40] + "…: finished", "The agent finished its turn.", 3},
			{phone.Done, "Codex", "a\nb\u202ec", "Codex · a bc: finished", "The agent finished its turn.", 3},
			{phone.Waiting, "", "my-app", "AgentBell · my-app: needs your input", "The agent is waiting for your input or permission.", 4},
			{phone.Waiting, "Co\x1b[31mdex\r\n", "  ", "Co[31mdex: needs your input", "The agent is waiting for your input or permission.", 4},
		}
		for _, c := range cases {
			title, body, priority := phone.Message(c.kind, c.agent, c.project)
			if title != c.title || body != c.body || priority != c.priority {
				t.Errorf("Message(%s, %q, %q):\n got %q, %q, %d\nwant %q, %q, %d", c.kind, c.agent, c.project, title, body, priority, c.title, c.body, c.priority)
			}
		}
	})

	t.Run("SPEC-Alert-002-AC-10 phone.showProject false leaves the project out of what is sent", func(t *testing.T) {
		m := &machine{}
		p := phone.New(m.deps())
		env := envWith(t, phoneConfig("https://ntfy.sh", `, "showProject": false`))
		if outcome, code := p.Alert(context.Background(), env, phone.Waiting, "Codex", "secret-project"); outcome != "phone-sent" || code != "" {
			t.Fatalf("Alert: %s %s", outcome, code)
		}
		if len(m.requests) != 1 {
			t.Fatalf("%d requests", len(m.requests))
		}
		if title := sent(t, m.requests[0]).Title; title != "Codex: needs your input" {
			t.Errorf("the title sent: %q", title)
		}
		if strings.Contains(string(m.requests[0].body), "secret-project") {
			t.Errorf("the project was sent: %s", m.requests[0].body)
		}
	})
}

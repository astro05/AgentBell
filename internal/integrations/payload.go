// SPDX-License-Identifier: MIT

// Package integrations holds the Agents AgentBell knows (SPEC-Integrations-001): for each, where
// its Hooks go, what they look like, and what one of its hook calls means.
package integrations

import "encoding/json"

// Payload is what AgentBell takes from the JSON an Agent hands its Hook. Everything else in it
// is left alone.
type Payload struct{ Session, Message, NotificationType string }

// ReadPayload reads b, the JSON of one hook call. It never fails: a field that isn't there, or
// a payload that is missing, not JSON or not an object, gives empty fields.
func ReadPayload(b []byte) Payload {
	var fields map[string]json.RawMessage
	if json.Unmarshal(b, &fields) != nil {
		return Payload{}
	}
	// The first of names that holds a string with something in it. Agents differ in the names,
	// and rename them.
	first := func(names ...string) string {
		for _, name := range names {
			var s string
			if json.Unmarshal(fields[name], &s) == nil && s != "" {
				return s
			}
		}
		return ""
	}
	return Payload{
		Session:          first("session_id", "sessionId", "conversation_id", "conversationId"),
		Message:          first("message"),
		NotificationType: first("notification_type", "notificationType"),
	}
}

// SPDX-License-Identifier: MIT

package integrations_test

import (
	"testing"

	"github.com/astro05/AgentBell/internal/integrations"
)

func TestReadPayload(t *testing.T) {
	t.Run("SPEC-Integrations-001-AC-03 the session, message and notification type of a payload", func(t *testing.T) {
		for _, tc := range []struct {
			payload string
			want    integrations.Payload
		}{
			{`{"session_id":"a","message":"m"}`, integrations.Payload{Session: "a", Message: "m"}},
			{`{"sessionId":"b"}`, integrations.Payload{Session: "b"}},
			{`{"conversation_id":"c"}`, integrations.Payload{Session: "c"}},
			{`{"session_id":"","sessionId":"d"}`, integrations.Payload{Session: "d"}},
			{`[1]`, integrations.Payload{}},
			{`not json`, integrations.Payload{}},
			{`{"notificationType":"permission_prompt"}`, integrations.Payload{NotificationType: "permission_prompt"}},
			// More than the eight of the spec: the other names, and values that are no strings.
			{`{"conversationId":"e","notification_type":"idle_prompt"}`, integrations.Payload{Session: "e", NotificationType: "idle_prompt"}},
			{`{"session_id":7,"message":{"text":"m"},"sessionId":"f"}`, integrations.Payload{Session: "f"}},
			{`null`, integrations.Payload{}},
		} {
			if got := integrations.ReadPayload([]byte(tc.payload)); got != tc.want {
				t.Errorf("ReadPayload(%s) = %+v; want %+v", tc.payload, got, tc.want)
			}
		}
		if got := integrations.ReadPayload(nil); got != (integrations.Payload{}) {
			t.Errorf("ReadPayload(nil) = %+v; want nothing", got)
		}
	})

	t.Run("SPEC-Integrations-001-AC-48 the folder of a payload: a string, else the first entry of a list of roots", func(t *testing.T) {
		for _, tc := range []struct {
			payload, folder string
		}{
			{`{"cwd":"/w/a"}`, "/w/a"},
			{`{"cwd":"","workspacePaths":["","/w/b"]}`, "/w/b"},
			{`{"workspace_roots":["/w/c","/w/d"]}`, "/w/c"},
			{`{"workspaceRoots":["/w/e"]}`, "/w/e"},
			{`{"workspaceRoot":"/w/f"}`, "/w/f"},
			{`{"cwd":7,"workspace_roots":[1,"/w/g"]}`, "/w/g"},
			{`{"cwd":{}}`, ""},
			{`[1]`, ""},
			// cwd comes first; a payload's other fields are read as AC-03 says.
			{`{"cwd":"/w/h","workspace_roots":["/w/i"],"session_id":"s"}`, "/w/h"},
		} {
			if got := integrations.ReadPayload([]byte(tc.payload)).Folder; got != tc.folder {
				t.Errorf("ReadPayload(%s).Folder = %q; want %q", tc.payload, got, tc.folder)
			}
		}
		if got := integrations.ReadPayload(nil); got != (integrations.Payload{}) {
			t.Errorf("ReadPayload(nil) = %+v; want nothing", got)
		}
		if got, want := integrations.ReadPayload([]byte(`{"cwd":"/w/h","session_id":"s","message":"m"}`)), (integrations.Payload{Session: "s", Message: "m", Folder: "/w/h"}); got != want {
			t.Errorf("ReadPayload = %+v; want %+v", got, want)
		}
	})
}

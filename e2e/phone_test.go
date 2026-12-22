// SPDX-License-Identifier: MIT

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestPhoneChannelIsMasked(t *testing.T) {
	t.Run("SPEC-001-AC-67 config list, list --json and get show the Channel name masked", func(t *testing.T) {
		const name = "ab-7f3k-9q2x-w4m8"
		environ, file := configIn(t.TempDir())
		// A server on this machine that isn't there: doctor asks it, and no test asks ntfy.sh.
		writeFile(t, file, `{"phone": {"enabled": true, "channel": "`+name+`", "server": "http://127.0.0.1:1"}}`)
		for _, args := range [][]string{{"config", "list"}, {"config", "list", "--json"}, {"config", "get", "phone.channel"}, {"doctor"}} {
			r := runIn(t, environ, agentbell, args...)
			if r.code != 0 || !strings.Contains(r.stdout, "ab-7f3k-••••-••••") {
				t.Errorf("%v: exit %d, stdout has no masked name:\n%s", args, r.code, r.stdout)
			}
			if strings.Contains(r.stdout+r.stderr, name) || strings.Contains(r.stdout+r.stderr, "9q2x") {
				t.Errorf("%v shows the Channel name in full:\n%s%s", args, r.stdout, r.stderr)
			}
		}
		// The one place that shows it in full, and it stays as it was in the file.
		if r := runIn(t, environ, agentbell, "phone"); r.code != 0 || !strings.Contains(r.stdout, name) {
			t.Errorf("phone: exit %d, stdout:\n%s", r.code, r.stdout)
		}
	})
}

func TestPhoneAlert(t *testing.T) {
	t.Run("SPEC-Alert-002-AC-16 notify sends the Phone alert of the Events the user chose, and logs what became of it", func(t *testing.T) {
		const name = "ab-7f3k-9q2x-w4m8"
		var mu sync.Mutex
		var posted []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			defer mu.Unlock()
			posted = append(posted, r.Method+" "+r.URL.Path+" "+string(body))
		}))
		defer server.Close()

		home := t.TempDir()
		environ, file := configIn(home)
		writeFile(t, file, `{`+noCooldown+`, "sound": {"enabled": false}, "phone": {"enabled": true, "channel": "`+name+`", "server": "`+server.URL+`"}}`)
		folder := filepath.Join(t.TempDir(), "my-app")
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		notify := func(event string) {
			t.Helper()
			r, _ := hookWith(t, environ, nil, func(ctx context.Context) *exec.Cmd {
				cmd := exec.CommandContext(ctx, agentbell, "notify", "--agent", "claude-code", "--event", event)
				cmd.Dir = folder
				return cmd
			})
			r.silent(t, "notify --event "+event)
		}

		notify("waiting")
		alerts := backgroundAlerts(t, home, 1)
		if want := "level=info cmd=alert agent=claude-code event=waiting outcome=phone-sent code="; alerts[0] != want {
			t.Errorf("the background alert logged %q; want %q", alerts[0], want)
		}
		mu.Lock()
		got := append([]string{}, posted...)
		mu.Unlock()
		if len(got) != 1 || !strings.HasPrefix(got[0], "POST / ") {
			t.Fatalf("the server got %q; want one POST /", got)
		}
		var message struct {
			Topic, Title, Message string
			Priority              int
		}
		if err := json.Unmarshal([]byte(strings.TrimPrefix(got[0], "POST / ")), &message); err != nil {
			t.Fatalf("the body %q: %v", got[0], err)
		}
		if message.Topic != name || message.Title != "Claude Code · my-app: needs your input" ||
			message.Message != "The agent is waiting for your input or permission." || message.Priority != 4 {
			t.Errorf("the message: %+v", message)
		}

		// done has no Phone alert by default, and nothing else is on: no background process.
		notify("done")
		if log := records(home, "notify"); len(log) != 2 || !strings.Contains(log[1], "event=done outcome=skipped-disabled") {
			t.Errorf("notify logged %q; want the second to be skipped-disabled", log)
		}
		mu.Lock()
		if len(posted) != 1 {
			t.Errorf("a done Alert was sent to the phone: %q", posted)
		}
		mu.Unlock()

		// The server is gone: the Alert goes on, and the log says why the phone got nothing.
		server.Close()
		notify("waiting")
		alerts = backgroundAlerts(t, home, 2)
		if want := "level=warn cmd=alert agent=claude-code event=waiting outcome=phone-failed code=E_PHONE_SEND"; alerts[1] != want {
			t.Errorf("with the server gone the background alert logged %q; want %q", alerts[1], want)
		}
		log, err := os.ReadFile(logFile(home))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(log, []byte(name)) || bytes.Contains(log, []byte("9q2x")) || bytes.Contains(log, []byte("my-app")) {
			t.Errorf("the log holds the Channel name or the project:\n%s", log)
		}
	})
}

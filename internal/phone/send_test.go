// SPDX-License-Identifier: MIT

package phone_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/config"
	"github.com/astro05/AgentBell/internal/phone"
)

// got is what a local server was sent.
type got struct {
	mu       sync.Mutex
	requests []*http.Request
	bodies   []string
}

func (g *got) add(r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.requests, g.bodies = append(g.requests, r), append(g.bodies, string(body))
}

func (g *got) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.requests)
}

// server is a local HTTP server that answers every request with status, and keeps what it got.
func server(t *testing.T, status int, header map[string]string) (*httptest.Server, *got) {
	t.Helper()
	var g got
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.add(r)
		for name, value := range header {
			w.Header().Set(name, value)
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(s.Close)
	return s, &g
}

// envWith is the Env of a run whose config file holds text (entry point E3).
func envWith(t *testing.T, text string) cli.Env {
	t.Helper()
	m := &machine{}
	m.write(t, text)
	c, problems := config.Load(filepath.Join(m.dir, "config.json"))
	if len(problems) > 0 {
		t.Fatalf("config problems: %v", problems)
	}
	return cli.Env{Config: c, Build: cli.BuildInfo{Version: "9.9.9"}, Now: time.Now}
}

func phoneConfig(server, rest string) string {
	return `{"phone": {"enabled": true, "channel": "ab-7f3k-9q2x-w4m8", "server": "` + server + `"` + rest + `}}`
}

func TestAlert(t *testing.T) {
	t.Run("SPEC-Alert-002-AC-09 one POST with the JSON message, by this OS's own HTTP", func(t *testing.T) {
		s, g := server(t, http.StatusOK, nil)
		p := phone.New(phone.Deps{}) // the real Do
		outcome, code := p.Alert(context.Background(), envWith(t, phoneConfig(s.URL, "")), phone.Waiting, "Claude Code", "my-app")
		if outcome != "phone-sent" || code != "" {
			t.Fatalf("Alert: %s %s; want phone-sent", outcome, code)
		}
		if g.count() != 1 {
			t.Fatalf("the server got %d requests; want 1", g.count())
		}
		r := g.requests[0]
		if r.Method != http.MethodPost || r.URL.Path != "/" || r.URL.RawQuery != "" {
			t.Errorf("the request: %s %s", r.Method, r.URL)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("Content-Type: %q", ct)
		}
		if ua := r.Header.Get("User-Agent"); ua != "agentbell/9.9.9" {
			t.Errorf("User-Agent: %q", ua)
		}
		want := `{"topic":"ab-7f3k-9q2x-w4m8","title":"Claude Code · my-app: needs your input","message":"The agent is waiting for your input or permission.","priority":4}`
		if g.bodies[0] != want {
			t.Errorf("the body:\n got %s\nwant %s", g.bodies[0], want)
		}
	})

	t.Run("SPEC-Alert-002-AC-11 a server that refuses, redirects, hangs or isn't there", func(t *testing.T) {
		alert := func(url string, wait time.Duration) (string, string, time.Duration) {
			p := phone.New(phone.Deps{})
			if wait != 0 {
				p.SetWait(wait)
			}
			started := time.Now()
			outcome, code := p.Alert(context.Background(), envWith(t, phoneConfig(url, "")), phone.Error, "Codex", "api")
			return outcome, code, time.Since(started)
		}

		busy, busyGot := server(t, http.StatusTooManyRequests, nil)
		if outcome, code, _ := alert(busy.URL, 0); outcome != "phone-failed" || code != "E_PHONE_RATE" {
			t.Errorf("429: %s %s; want phone-failed E_PHONE_RATE", outcome, code)
		}
		broken, brokenGot := server(t, http.StatusInternalServerError, nil)
		if outcome, code, _ := alert(broken.URL, 0); outcome != "phone-failed" || code != "E_PHONE_SERVER" {
			t.Errorf("500: %s %s; want phone-failed E_PHONE_SERVER", outcome, code)
		}
		elsewhere, elsewhereGot := server(t, http.StatusOK, nil)
		moved, movedGot := server(t, http.StatusFound, map[string]string{"Location": elsewhere.URL + "/"})
		if outcome, code, _ := alert(moved.URL, 0); outcome != "phone-failed" || code != "E_PHONE_SERVER" {
			t.Errorf("302: %s %s; want phone-failed E_PHONE_SERVER", outcome, code)
		}
		if elsewhereGot.count() != 0 {
			t.Errorf("the redirect was followed: the other server got %d requests", elsewhereGot.count())
		}
		for name, g := range map[string]*got{"429": busyGot, "500": brokenGot, "302": movedGot} {
			if g.count() != 1 {
				t.Errorf("the %s server got %d requests; want 1 (no second try)", name, g.count())
			}
		}

		// A server that takes the connection and never answers.
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		var held []net.Conn
		var holding sync.Mutex
		go func() {
			for {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				holding.Lock()
				held = append(held, conn)
				holding.Unlock()
			}
		}()
		t.Cleanup(func() {
			_ = listener.Close()
			holding.Lock()
			defer holding.Unlock()
			for _, conn := range held {
				_ = conn.Close()
			}
		})
		outcome, code, took := alert("http://"+listener.Addr().String(), 200*time.Millisecond)
		if outcome != "phone-failed" || code != "E_PHONE_SEND" {
			t.Errorf("a server that never answers: %s %s; want phone-failed E_PHONE_SEND", outcome, code)
		}
		if took > time.Second {
			t.Errorf("a server that never answers held Alert for %s; the wait was 200 ms", took)
		}
		holding.Lock()
		if len(held) > 1 {
			t.Errorf("the server that never answers got %d connections; want one, and no second try", len(held))
		}
		holding.Unlock()

		// Another server than ntfy.sh isn't told about ntfy.sh's limit.
		own := &machine{do: func() (int, error) { return 429, nil }}
		own.write(t, phoneConfig("https://ntfy.example.org", ""))
		if got := own.run(t, "phone", "test"); !strings.Contains(got.stderr, "(E_PHONE_RATE)") || strings.Contains(got.stderr, "250") {
			t.Errorf("a 429 from another server: %q", got.stderr)
		}

		// A port nobody listens on.
		free, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		address := free.Addr().String()
		_ = free.Close()
		if outcome, code, _ := alert("http://"+address, 2*time.Second); outcome != "phone-failed" || code != "E_PHONE_SEND" {
			t.Errorf("a closed port: %s %s; want phone-failed E_PHONE_SEND", outcome, code)
		}
	})

	t.Run("SPEC-Alert-002-AC-09 a server named by its IPv6 address gets the message too", func(t *testing.T) {
		listener, err := net.Listen("tcp6", "[::1]:0")
		if err != nil {
			t.Skip("this machine has no IPv6 loopback:", err)
		}
		var g got
		s := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { g.add(r) }))
		s.Listener = listener
		s.Start()
		t.Cleanup(s.Close)
		outcome, code := phone.New(phone.Deps{}).Alert(context.Background(), envWith(t, phoneConfig(s.URL, "")), phone.Waiting, "Codex", "api")
		if outcome != "phone-sent" || code != "" || g.count() != 1 {
			t.Errorf("Alert to %s: %s %s, %d requests; want phone-sent and one", s.URL, outcome, code, g.count())
		}
	})

	t.Run("SPEC-Alert-002-AC-11 Alert never panics, and a Do that does is a failed send", func(t *testing.T) {
		p := phone.New(phone.Deps{Do: func(context.Context, string, string, []byte, string) (int, error) { panic("boom") }})
		outcome, code := p.Alert(context.Background(), envWith(t, phoneConfig("https://ntfy.sh", "")), phone.Done, "Codex", "")
		if outcome != "phone-failed" || code != "E_PHONE_SEND" {
			t.Errorf("a Do that panics: %s %s; want phone-failed E_PHONE_SEND", outcome, code)
		}
	})
}

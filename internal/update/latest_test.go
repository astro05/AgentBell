// SPDX-License-Identifier: MIT

package update_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
	"github.com/astro05/AgentBell/internal/update"
)

// github stands in for GitHub's "latest" redirect: it names tag, or fails, and records each request.
type github struct {
	tag      string
	fail     bool
	requests []string // "<target> <user agent> <followed or not>"
}

func (g *github) get(_ context.Context, target, agent string, follow bool) (*update.Response, error) {
	g.requests = append(g.requests, target+" "+agent+" "+map[bool]string{true: "followed", false: "not followed"}[follow])
	if g.fail {
		return nil, errors.New("no route to host")
	}
	return &update.Response{Status: 302, Location: "https://github.com/astro05/AgentBell/releases/tag/" + g.tag, Body: io.NopCloser(strings.NewReader(""))}, nil
}

func TestLatest(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-49 the newer release is asked for at most once a day, and never for a dev or go install copy", func(t *testing.T) {
		home := t.TempDir()
		start := time.Date(2027, 1, 4, 9, 0, 0, 0, time.UTC)
		// ask is Latest for a program of version, installed at exe, at start + after.
		ask := func(g *github, state, version, exe string, after time.Duration) string {
			latest := update.Latest(update.Deps{
				Get:        g.get,
				Executable: func() (string, error) { return exe, nil },
				Home:       func() (string, error) { return home, nil },
			})
			return latest(context.Background(), cli.Env{
				Getenv: func(string) string { return "" },
				Dirs:   platform.Dirs{State: state},
				Now:    func() time.Time { return start.Add(after) },
				Build:  cli.BuildInfo{Version: version},
			})
		}
		standalone := filepath.Join(home, "bin", "agentbell")
		const request = "https://github.com/astro05/AgentBell/releases/latest agentbell/1.3.2 not followed"

		state := t.TempDir()
		g := &github{tag: "v1.4.0"}
		if got := ask(g, state, "1.3.2", standalone, 0); got != "v1.4.0" || len(g.requests) != 1 || g.requests[0] != request {
			t.Fatalf("the first: %q after %q; want v1.4.0 after one request %q", got, g.requests, request)
		}
		if b, err := os.ReadFile(filepath.Join(state, "update", "check.json")); err != nil || !strings.Contains(string(b), `"latest":"v1.4.0"`) {
			t.Errorf("check.json: %q (%v); want the tag v1.4.0 in it", b, err)
		}
		if got := ask(g, state, "1.3.2", standalone, 23*time.Hour); got != "v1.4.0" || len(g.requests) != 1 {
			t.Errorf("23 h later: %q, %d requests; want v1.4.0 and no new request", got, len(g.requests))
		}
		g.tag = "v1.3.2"
		if got := ask(g, state, "1.3.2", standalone, 24*time.Hour); got != "" || len(g.requests) != 2 {
			t.Errorf("24 h later, latest v1.3.2: %q, %d requests; want none newer after a second request", got, len(g.requests))
		}

		state = t.TempDir()
		g = &github{tag: "v1.4.0"}
		ask(g, state, "1.3.2", standalone, 0)
		g.fail = true
		if got := ask(g, state, "1.3.2", standalone, 24*time.Hour); got != "v1.4.0" || len(g.requests) != 2 {
			t.Errorf("a failed request: %q, %d requests; want the last known v1.4.0 after a second request", got, len(g.requests))
		}
		if ask(g, state, "1.3.2", standalone, 24*time.Hour+59*time.Minute); len(g.requests) != 2 {
			t.Errorf("59 min after a failure: %d requests; want no new one", len(g.requests))
		}
		if ask(g, state, "1.3.2", standalone, 25*time.Hour); len(g.requests) != 3 {
			t.Errorf("1 h after a failure: %d requests; want a third", len(g.requests))
		}
		state = t.TempDir()
		g = &github{fail: true}
		if got := ask(g, state, "1.3.2", standalone, 0); got != "" || len(g.requests) != 1 {
			t.Errorf("a first request that fails: %q, %d requests; want none newer after one request", got, len(g.requests))
		}

		for name, c := range map[string][2]string{
			"a dev build":       {"dev", standalone},
			"a go install copy": {"1.3.2", filepath.Join(home, "go", "bin", "agentbell")},
		} {
			state, g := t.TempDir(), &github{tag: "v1.4.0"}
			got := ask(g, state, c[0], c[1], 0)
			_, err := os.Stat(filepath.Join(state, "update"))
			if got != "" || len(g.requests) != 0 || err == nil {
				t.Errorf("%s: %q, %d requests, state written %v; want nothing asked and nothing written", name, got, len(g.requests), err == nil)
			}
		}
	})
}

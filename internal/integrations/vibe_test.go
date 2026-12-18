// SPDX-License-Identifier: MIT

package integrations_test

import (
	"context"
	"slices"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

func TestVibe(t *testing.T) {
	v := integration(t, "vibe")
	ctx := context.Background()
	const hooks = ".vibe/hooks.toml"
	cmd := setup.HookCommand{Exe: goldenExe}

	t.Run("SPEC-Integrations-001-AC-31 Mistral Vibe's hooks.toml gets four named notification hooks", func(t *testing.T) {
		user := testdata(t, "vibe/user-hooks.toml")
		for _, fx := range []setuptest.Fixture{
			{Name: "no hooks file", Files: map[string][]byte{".vibe/config.toml": []byte("")}},
			{Name: "the user's hooks", Files: map[string][]byte{hooks: user}},
			{Name: "another home folder", Files: map[string][]byte{"v/hooks.toml": user}, Env: map[string]string{"VIBE_HOME": "$HOME/v"}},
			{Name: "broken hooks file", Files: map[string][]byte{hooks: testdata(t, "vibe/broken.toml")}, WantChecks: []string{setuptest.CheckBroken}},
		} {
			t.Run(fx.Name, func(t *testing.T) { setuptest.Run(t, v, fx) })
		}
		home := t.TempDir()
		put(t, home, map[string][]byte{hooks: user})
		changes, err := v.Install(ctx, system(home, nil), cmd)
		if err != nil || len(changes) != 1 {
			t.Fatalf("Install: %v, changes %+v; want one change", err, changes)
		}
		golden(t, "vibe/after-user-hooks.toml", changes[0].After)
		var file struct {
			Hooks []struct{ Name, Type, Match, Command string }
		}
		if err := toml.Unmarshal(changes[0].After, &file); err != nil || len(file.Hooks) != 7 {
			t.Fatalf("the result has %d hooks, %v; want the user's, four and the two start hooks", len(file.Hooks), err)
		}
		names := map[string]bool{}
		for _, h := range file.Hooks {
			if names[h.Name] {
				t.Errorf("the name %q is there twice", h.Name)
			}
			names[h.Name] = true
		}
		for _, want := range []string{"agentbell-done", "agentbell-waiting", "agentbell-question", "agentbell-error", "agentbell-running-prompt", "agentbell-running-tool"} {
			if !names[want] {
				t.Errorf("no hook named %s", want)
			}
		}
	})

	t.Run("SPEC-Integrations-001-AC-32 Mistral Vibe's own notifications, and its four notifications mapped", func(t *testing.T) {
		for _, tc := range []struct {
			config string // "-": none
			want   []string
		}{
			{"-", []string{"Mistral Vibe enable_notifications"}},
			{"enable_notifications = true\n", []string{"Mistral Vibe enable_notifications"}},
			{"enable_notifications = false\n", nil},
		} {
			home := t.TempDir()
			put(t, home, map[string][]byte{hooks: []byte("")})
			if tc.config != "-" {
				put(t, home, map[string][]byte{".vibe/config.toml": []byte(tc.config)})
			}
			if got := v.OwnNotifications(ctx, system(home, nil)); !slices.Equal(got, tc.want) {
				t.Errorf("config.toml %q: OwnNotifications is %q; want %q", tc.config, got, tc.want)
			}
		}
		if got := v.OwnNotifications(ctx, system(t.TempDir(), nil)); got != nil {
			t.Errorf("without Vibe OwnNotifications is %q; want none", got)
		}
		events := map[string]alert.Event{"turn_completed.json": alert.EventDone, "approval_requested.json": alert.EventWaiting, "question_asked.json": alert.EventWaiting, "turn_failed.json": alert.EventError}
		mapAll(t, v, "vibe", map[string]alert.Mapped{
			"turn_completed.json":     {Event: alert.EventDone, Session: "vb-1"},
			"approval_requested.json": {Event: alert.EventWaiting, Session: "vb-1", Message: "Vibe needs your approval to run file_system.bash"},
			"question_asked.json":     {Event: alert.EventWaiting, Session: "vb-1", Message: "Vibe has a question for you"},
			"turn_failed.json":        {Event: alert.EventError, Session: "vb-1"},
		}, func(file string) alert.Event { return events[file] })
		if d := v.Detect(ctx, system(t.TempDir(), nil, "vibe")); !d.Installed || d.Version != "9.9.9 (vibe --version)" {
			t.Errorf("Detect with vibe on PATH: %+v", d)
		}
	})
}

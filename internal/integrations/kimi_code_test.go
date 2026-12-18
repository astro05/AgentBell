// SPDX-License-Identifier: MIT

package integrations_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/integrations"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

// mapAll checks Map for each payload sample of an Agent: the file name, the Hook's Event, and
// what Map must give.
// noFolder is m without its Folder: the Map tests of each Agent check Event, Session and
// Message; AC-49 checks the Folder.
func noFolder(m alert.Mapped, ok bool) (alert.Mapped, bool) {
	m.Folder = ""
	return m, ok
}

func mapAll(t *testing.T, in setup.Integration, dir string, cases map[string]alert.Mapped, event func(file string) alert.Event) {
	t.Helper()
	for file, want := range cases {
		if got, ok := noFolder(in.Map(alert.HookInput{Event: event(file), Payload: testdata(t, dir+"/payloads/"+file)})); !ok || got != want {
			t.Errorf("Map of %s gives %+v, %v; want %+v", file, got, ok, want)
		}
	}
}

func TestKimiCode(t *testing.T) {
	kimi := integration(t, "kimi-code")
	ctx := context.Background()
	const config = ".kimi-code/config.toml"
	cmd := setup.HookCommand{Exe: goldenExe}

	t.Run("SPEC-Integrations-001-AC-23 Kimi Code's config.toml gets a block of three [[hooks]] with three keys each", func(t *testing.T) {
		user := testdata(t, "kimi-code/user-config.toml")
		for _, fx := range []setuptest.Fixture{
			{Name: "no config file", Files: map[string][]byte{".kimi-code/sessions/x.json": []byte("{}\n")}},
			{Name: "the user's hooks and comments", Files: map[string][]byte{config: user}},
			{Name: "no final line break", Files: map[string][]byte{config: testdata(t, "kimi-code/no-final-newline.toml")}},
			{Name: "another home folder", Files: map[string][]byte{"k/config.toml": user}, Env: map[string]string{"KIMI_CODE_HOME": "$HOME/k"}},
			{Name: "broken config", Files: map[string][]byte{config: testdata(t, "kimi-code/broken.toml")}, WantChecks: []string{setuptest.CheckBroken}},
		} {
			t.Run(fx.Name, func(t *testing.T) { setuptest.Run(t, kimi, fx) })
		}
		home := t.TempDir()
		put(t, home, map[string][]byte{config: user})
		changes, err := kimi.Install(ctx, system(home, nil), cmd)
		if err != nil || len(changes) != 1 {
			t.Fatalf("Install: %v, changes %+v; want one change", err, changes)
		}
		golden(t, "kimi-code/after-user-config.toml", changes[0].After)
		var cfg struct{ Hooks []map[string]any }
		if err := toml.Unmarshal(changes[0].After, &cfg); err != nil || len(cfg.Hooks) != 6 {
			t.Fatalf("the result has %d hooks, %v; want the user's and AgentBell's five", len(cfg.Hooks), err)
		}
		for i, want := range []string{"Stop", "PermissionRequest", "StopFailure", "UserPromptSubmit", "PreToolUse"} {
			hook := cfg.Hooks[i+1]
			keys := make([]string, 0, len(hook))
			for key := range hook {
				keys = append(keys, key)
			}
			slices.Sort(keys)
			if !slices.Equal(keys, []string{"command", "event", "timeout"}) || hook["event"] != want {
				t.Errorf("AgentBell's hook %d is %v; want exactly event %s, command and timeout (D12)", i+1, hook, want)
			}
		}
		// A hooks list written inline leaves no room for AgentBell's tables: E_CONFLICT.
		home = t.TempDir()
		put(t, home, map[string][]byte{config: []byte("hooks = []\n")})
		var e *edit.Error
		if _, err := kimi.Install(ctx, system(home, nil), cmd); !errors.As(err, &e) || e.Code != edit.CodeConflict {
			t.Errorf("Install with an inline hooks list: %v; want E_CONFLICT", err)
		}
		mapAll(t, kimi, "kimi-code", map[string]alert.Mapped{
			"stop.json":               {Event: alert.EventDone, Session: "km-1"},
			"permission-request.json": {Event: alert.EventWaiting, Session: "km-1"},
			"stop-failure.json":       {Event: alert.EventError, Session: "km-1"},
		}, func(file string) alert.Event {
			return map[string]alert.Event{"stop.json": alert.EventDone, "permission-request.json": alert.EventWaiting, "stop-failure.json": alert.EventError}[file]
		})
	})

	t.Run("SPEC-Integrations-001-AC-24 only Kimi CLI 1.x: not detected, and setup says why", func(t *testing.T) {
		home := t.TempDir()
		put(t, home, map[string][]byte{".kimi/config.toml": []byte("default_model = \"k1\"\n")})
		sys := system(home, nil, "kimi")
		want := "Kimi CLI 1.x (archived) found; AgentBell supports Kimi Code 2.x"
		if d := kimi.Detect(ctx, sys); d.Installed || d.Evidence != want {
			t.Errorf("Detect with only ~/.kimi: %+v; want not installed, with %q", d, want)
		}
		s := setup.New(setup.Deps{
			Integrations: integrations.All(),
			System:       func(cli.Env) setup.System { return sys },
			Hook:         func(cli.Env, setup.System) setup.HookCommand { return cmd },
		})
		var stdout, stderr bytes.Buffer
		exit := cli.Run(ctx, s.Commands(), []string{"setup", "--agents", "kimi-code", "--yes"}, cli.Env{
			Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr, Getenv: func(string) string { return "" },
		})
		if exit == 0 || !strings.Contains(stderr.String(), "(E_NOT_DETECTED)") || !strings.Contains(stderr.String(), want) {
			t.Errorf("setup --agents kimi-code with only 1.x: exit %d, stderr %q; want E_NOT_DETECTED with %q", exit, stderr.String(), want)
		}
		put(t, home, map[string][]byte{".kimi-code/config.toml": []byte("")})
		if d := kimi.Detect(ctx, sys); !d.Installed || d.Version != "9.9.9 (kimi --version)" {
			t.Errorf("Detect with ~/.kimi-code: %+v; want installed, with kimi's version", d)
		}
	})
}

// SPDX-License-Identifier: MIT

package integrations_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

func TestAider(t *testing.T) {
	a := integration(t, "aider")
	ctx := context.Background()
	const conf = ".aider.conf.yml"
	cmd := setup.HookCommand{Exe: goldenExe}

	t.Run("SPEC-Integrations-001-AC-33 Aider's config gets a block of exactly two keys", func(t *testing.T) {
		for _, fx := range []setuptest.Fixture{
			{Name: "no config file", Files: map[string][]byte{".aider.chat.history.md": []byte("# chat\n")}},
			{Name: "the user's commented config", Files: map[string][]byte{conf: testdata(t, "aider/user-conf.yml")}},
			{Name: "broken config", Files: map[string][]byte{conf: testdata(t, "aider/broken.yml")}, WantChecks: []string{setuptest.CheckBroken}},
		} {
			t.Run(fx.Name, func(t *testing.T) { setuptest.Run(t, a, fx) })
		}
		home := t.TempDir()
		put(t, home, map[string][]byte{conf: testdata(t, "aider/user-conf.yml")})
		changes, err := a.Install(ctx, system(home, nil), cmd)
		if err != nil || len(changes) != 1 {
			t.Fatalf("Install: %v, changes %+v; want one change", err, changes)
		}
		golden(t, "aider/after-user-conf.yml", changes[0].After)
		body, ok := edit.HasBlock(changes[0].After)
		var keys map[string]any
		if !ok || yaml.Unmarshal([]byte(body), &keys) != nil || len(keys) != 2 ||
			keys["notifications"] != true || keys["notifications-command"] != "agentbell notify --agent aider --event waiting" {
			t.Errorf("the block is %q; want exactly notifications: true and the notifications-command", body)
		}
	})

	t.Run("SPEC-Integrations-001-AC-34 Aider's own keys are a conflict; the project note; the Hook waits", func(t *testing.T) {
		for _, conf := range []string{"notifications-command: say done\n", "notifications: false\n", "notifications_command: say done\n"} {
			home := t.TempDir()
			put(t, home, map[string][]byte{".aider.conf.yml": []byte(conf)})
			key := strings.TrimSpace(conf[:strings.IndexByte(conf, ':')])
			changes, err := a.Install(ctx, system(home, nil), cmd)
			var e *edit.Error
			if !errors.As(err, &e) || e.Code != edit.CodeConflict || !strings.Contains(e.Message, key) || changes != nil {
				t.Errorf("Install over %q: %v, %d changes; want E_CONFLICT naming %s, no change", conf, err, len(changes), key)
			}
		}
		home := t.TempDir()
		sys := system(home, nil, "aider")
		changes, err := a.Install(ctx, sys, cmd)
		if err != nil {
			t.Fatal(err)
		}
		applied(t, changes)
		if st := a.Check(ctx, sys, cmd); st.State != setup.HookInstalled || !slices.Equal(st.Notes, []string{"A project's own .aider.conf.yml can override these settings"}) {
			t.Errorf("after setup Check is %q with notes %q; want installed and the project note", st.State, st.Notes)
		}
		if got, ok := a.Map(alert.HookInput{Event: alert.EventWaiting}); !ok || got != (alert.Mapped{Event: alert.EventWaiting}) {
			t.Errorf("Map of Aider's call gives %+v, %v; want waiting", got, ok)
		}
		if d := a.Detect(ctx, sys); !d.Installed || d.Version != "9.9.9 (aider --version)" {
			t.Errorf("Detect with aider on PATH: %+v", d)
		}
		if d := a.Detect(ctx, system(t.TempDir(), nil)); d.Installed {
			t.Errorf("Detect without aider: %+v; want not installed", d)
		}
	})
}

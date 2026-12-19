// SPDX-License-Identifier: MIT

package tray_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/tray"
	"github.com/astro05/AgentBell/internal/tray/host"
)

// turnOn runs tr.TurnOn in m's environment, as setup does.
func (m *machine) turnOn(ctx context.Context, tr *tray.Tray) error {
	var err error
	cmd := cli.Command{Name: "turn-on", Run: func(ctx context.Context, env cli.Env, _ []string) error {
		err = tr.TurnOn(ctx, env)
		return nil
	}}
	cli.Run(ctx, []cli.Command{cmd}, []string{"turn-on"}, cli.Env{
		Stdin: strings.NewReader(""), Stdout: io.Discard, Stderr: io.Discard, Getenv: m.getenv,
		Console: func(io.Writer) (int, bool) { return 0, false },
	})
	return err
}

// autostartOn reads `tray --json`: whether the sign-in entry is there.
func (m *machine) autostartOn(t *testing.T) bool {
	t.Helper()
	var r struct{ Autostart bool }
	out := m.run(t.Context(), "tray", "--json")
	if err := json.NewDecoder(bytes.NewBufferString(out.stdout)).Decode(&r); err != nil {
		t.Fatalf("tray --json: %q: %v", out.stdout, err)
	}
	return r.Autostart
}

func TestTurnOn(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-44 TurnOn writes the sign-in entry and starts the Tray; with no tray, or a failed start, the entry is removed again", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Cleanup(tray.SetRunKey(`Software\AgentBell-test\Run`))
		}

		// A desktop with a tray: the entry, and one Tray, however often it is turned on.
		m := newMachine(t)
		ctx, cancel := context.WithCancel(t.Context())
		m.ctx = ctx
		defer func() {
			cancel()
			time.Sleep(100 * time.Millisecond)
		}()
		t.Cleanup(func() { m.run(context.Background(), "tray", "--autostart", "off") })
		if err := m.turnOn(t.Context(), m.newTray()); err != nil {
			t.Fatalf("TurnOn: %v", err)
		}
		if !tray.Running(m.dirs) || !m.autostartOn(t) {
			t.Errorf("after TurnOn: running %v, sign-in entry %v; want both", tray.Running(m.dirs), m.autostartOn(t))
		}
		if err := m.turnOn(t.Context(), m.newTray()); err != nil || m.started.Load() != 1 {
			t.Errorf("TurnOn again: %v, %d starts; want nil and 1", err, m.started.Load())
		}

		// No tray on this desktop: the started Tray never beats.
		m2 := newMachine(t)
		quiet := tray.New(tray.Deps{
			Host:  func() host.Host { return m2.host },
			Start: func([]string) error { return nil },
			Exe:   func() (string, error) { return "agentbell", nil },
		})
		began := time.Now()
		if err := m2.turnOn(t.Context(), quiet); !errors.Is(err, host.ErrUnavailable) {
			t.Errorf("no tray: TurnOn = %v; want host.ErrUnavailable", err)
		}
		if took := time.Since(began); took > 5*time.Second {
			t.Errorf("no tray: TurnOn took %v; want about 3 s", took)
		}
		if m2.autostartOn(t) {
			t.Error("no tray: the sign-in entry is left")
		}

		// A start that fails.
		m3 := newMachine(t)
		failing := tray.New(tray.Deps{
			Host:  func() host.Host { return m3.host },
			Start: func([]string) error { return errors.New("no such file") },
			Exe:   func() (string, error) { return "agentbell", nil },
		})
		if err := m3.turnOn(t.Context(), failing); err == nil || err.Error() != "no such file" {
			t.Errorf("failed start: TurnOn = %v; want its error", err)
		}
		if m3.autostartOn(t) {
			t.Error("failed start: the sign-in entry is left")
		}
	})
}

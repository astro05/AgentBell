// SPDX-License-Identifier: MIT

//go:build e2efake

// The build of the end-to-end tests (go build -tags e2efake): the Agents are fakes that the test
// describes, so that setup, uninstall and status can be run as a user runs them without one real
// Agent's files. Release builds never hold this file.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"
	_ "time/tzdata" // E2EFAKE_TZ names a zone on a machine without a zone database too

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
	"github.com/astro05/AgentBell/internal/tray"
)

// The variables of the test build. Not AGENTBELL_*: those are the user's settings.
const (
	fakeAgentsVar = "E2EFAKE_AGENTS" // the fake Agents: a JSON list of setuptest.Fake
	fakeRecordVar = "E2EFAKE_RECORD" // a file that gets a line for each thing done outside HOME
	fakeNowVar    = "E2EFAKE_NOW"    // the time the run starts at, RFC 3339; unset: the machine's clock
	fakeTZVar     = "E2EFAKE_TZ"     // the local time zone, an IANA name; unset: the machine's
	// fakeRunningVar is what Dispatch does with a running Request: "fail" records it and fails,
	// "block" waits 5 s first; unset: records it.
	fakeRunningVar = "E2EFAKE_RUNNING"
	// fakeTrayVar "none" makes the First setup's Tray find no tray on the desktop.
	fakeTrayVar = "E2EFAKE_TRAY"
)

// agents returns the fake Agents the test asked for.
func agents() []setup.Integration {
	var fakes []*setuptest.Fake
	if err := json.Unmarshal([]byte(os.Getenv(fakeAgentsVar)), &fakes); err != nil {
		fmt.Fprintf(os.Stderr, "agentbell (test build): %s: %v\n", fakeAgentsVar, err)
		os.Exit(1)
	}
	known := make([]setup.Integration, len(fakes))
	for i, f := range fakes {
		known[i] = f
	}
	return known
}

// removeAppRegistration records that it was called, and leaves the registry alone.
func removeAppRegistration() error { return record("RemoveAppRegistration") }

// stopTray and removeAutostart record that they were called, and leave the machine's Tray and
// sign-in entries alone.
func stopTray(context.Context, cli.Env) error { return record("StopTray") }

func removeAutostart(cli.Env) error { return record("RemoveAutostart") }

// turnOnTray records that the First setup turned the Tray on, and starts none; with
// E2EFAKE_TRAY=none it answers that this desktop has no tray.
func turnOnTray(*tray.Tray) func(context.Context, cli.Env) error {
	return func(context.Context, cli.Env) error {
		if err := record("TurnOnTray"); err != nil {
			return err
		}
		if os.Getenv(fakeTrayVar) == "none" {
			return setup.ErrNoTray
		}
		return nil
	}
}

// dispatcher records each Request the Wrapper gives, and gives no Alert.
func dispatcher(*alert.Alerter) func(context.Context, cli.Env, alert.Request) alert.Outcome {
	return func(_ context.Context, _ cli.Env, r alert.Request) alert.Outcome {
		mode := ""
		if r.Event == alert.EventRunning {
			mode = os.Getenv(fakeRunningVar)
		}
		if mode == "block" {
			time.Sleep(5 * time.Second)
		}
		line := fmt.Sprintf("Dispatch agent=%s event=%s session=%s folder=%q", r.Agent, r.Event, r.Session, r.Folder)
		if r.Process != nil {
			start := int64(0) // none: the process had ended
			if !r.Process.Start.IsZero() {
				start = r.Process.Start.UnixMilli()
			}
			line += fmt.Sprintf(" process=%d start=%d exe=%s", r.Process.PID, start, r.Process.Exe)
		}
		if record(line) != nil || mode == "fail" {
			return alert.OutcomeFailed
		}
		return alert.OutcomeHandedOff
	}
}

// record adds line to the file of fakeRecordVar.
func record(line string) error {
	f, err := os.OpenFile(os.Getenv(fakeRecordVar), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(line + "\n"); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// clock is the clock the test asked for: it starts at E2EFAKE_NOW and runs on from there, in
// the zone of E2EFAKE_TZ.
func clock() func() time.Time {
	if name := os.Getenv(fakeTZVar); name != "" {
		loc, err := time.LoadLocation(name)
		if err != nil {
			fmt.Fprintf(os.Stderr, "agentbell (test build): %s: %v\n", fakeTZVar, err)
			os.Exit(1)
		}
		time.Local = loc
	}
	value := os.Getenv(fakeNowVar)
	if value == "" {
		return nil
	}
	start, err := time.Parse(time.RFC3339, value)
	if err != nil {
		fmt.Fprintf(os.Stderr, "agentbell (test build): %s: %v\n", fakeNowVar, err)
		os.Exit(1)
	}
	began := time.Now()
	return func() time.Time { return start.Add(time.Since(began)).Local() }
}

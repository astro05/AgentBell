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

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

// The variables of the test build. Not AGENTBELL_*: those are the user's settings.
const (
	fakeAgentsVar = "E2EFAKE_AGENTS" // the fake Agents: a JSON list of setuptest.Fake
	fakeRecordVar = "E2EFAKE_RECORD" // a file that gets a line for each thing done outside HOME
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

// dispatcher records each Request the Wrapper gives, and gives no Alert.
func dispatcher(*alert.Alerter) func(context.Context, cli.Env, alert.Request) alert.Outcome {
	return func(_ context.Context, _ cli.Env, r alert.Request) alert.Outcome {
		if record(fmt.Sprintf("Dispatch agent=%s event=%s session=%s folder=%q", r.Agent, r.Event, r.Session, r.Folder)) != nil {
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

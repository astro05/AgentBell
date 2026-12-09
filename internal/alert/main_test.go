// SPDX-License-Identifier: MIT

package alert_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/cli"
)

// The test binary also plays a Hook's process: several of them, started at once, are what a
// Cooldown has to hold against (SPEC-Alert-001 INV-04).
const (
	helperVar = "AGENTBELL_TEST_HELPER"
	stateVar  = "AGENTBELL_TEST_STATE" // the folder that holds the helper's state folder
	meetVar   = "AGENTBELL_TEST_MEET"  // the folder in which the helpers and their test meet

	// In the meeting folder a helper writes ready-<pid> once it runs, and then waits for the
	// file goFile: the moment at which all helpers call Dispatch, in Unix nanoseconds.
	readyPrefix = "ready-"
	goFile      = "go"
	helperWait  = 60 * time.Second // how long a helper waits for goFile, and its test for the helper
)

func TestMain(m *testing.M) {
	if os.Getenv(helperVar) == "dispatch" {
		dispatchOnce()
		return
	}
	os.Exit(m.Run())
}

// dispatchOnce waits for the moment it was given, hands one Alert for Agent a, session s1 to
// Dispatch, and prints what Dispatch answered. Nothing is started: the start function is a fake.
func dispatchOnce() {
	fail := func(err error) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	meet, state := os.Getenv(meetVar), os.Getenv(stateVar)
	if err := os.WriteFile(filepath.Join(meet, readyPrefix+strconv.Itoa(os.Getpid())), nil, 0o600); err != nil {
		fail(err)
	}
	var at int64
	for waited := time.Now(); ; time.Sleep(time.Millisecond) {
		// The test renames the file into place, so what can be read is the whole time.
		if text, err := os.ReadFile(filepath.Join(meet, goFile)); err == nil {
			if at, err = strconv.ParseInt(string(text), 10, 64); err != nil {
				fail(err)
			}
			break
		}
		if time.Since(waited) > helperWait {
			fail(errors.New("the test never said when to call Dispatch"))
		}
	}
	// The longest Cooldown there is: a helper that is late for the moment must not alert again.
	config := filepath.Join(state, "config.json")
	alerter := alert.New(alert.Deps{Players: func(cli.Env) []alert.Player { return []alert.Player{idlePlayer{}} }})
	alerter.SetStart(func([]string, []string) error { return nil })
	var outcome alert.Outcome
	run := cli.Command{Name: "run", Run: func(ctx context.Context, env cli.Env, _ []string) error {
		time.Sleep(time.Until(time.Unix(0, at)))
		outcome = alerter.Dispatch(ctx, env, alert.Request{Agent: "a", Session: "s1", Event: alert.EventDone})
		return nil
	}}
	code := cli.Run(context.Background(), append(alerter.Commands(), run), []string{"run"}, cli.Env{
		Stdin:  strings.NewReader(""),
		Stdout: io.Discard,
		Stderr: os.Stderr,
		Getenv: func(name string) string {
			switch name {
			case "XDG_STATE_HOME", "XDG_CACHE_HOME", "LOCALAPPDATA":
				return state
			case "AGENTBELL_CONFIG":
				return config
			}
			return ""
		},
	})
	fmt.Println(outcome)
	// Closed here, not left to the exit: a test binary built with -race sleeps before it exits.
	_ = os.Stdout.Close()
	os.Exit(code)
}

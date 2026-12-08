// SPDX-License-Identifier: MIT

package alert

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"runtime"

	"github.com/astro05/AgentBell/internal/alert/sound"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
)

// The codes `test` reports (SPEC-Alert-001 §4.2), and its exit codes (§3.2).
const (
	codeTestFailed = "E_TEST_FAILED"
	codeNoPlayer   = "E_NO_PLAYER" // the Sound is wanted and no player is usable

	exitAllFailed  = 1
	exitSomeFailed = 3
)

func (a *Alerter) testCommand() cli.Command {
	var asJSON bool
	return cli.Command{
		Name:    "test",
		Summary: "Play each Sound, to check that alerts work on this machine",
		Usage: `Usage: agentbell test [--json]

Plays each Sound in turn and says how it was played, or why it wasn't.

Flags:
  --json   print one JSON document instead of text

Exit codes: 0 when every step worked, 3 when some failed, 1 when all failed.
`,
		Flags: func(fs *flag.FlagSet) { fs.BoolVar(&asJSON, "json", false, "") },
		Run: func(ctx context.Context, env cli.Env, args []string) error {
			if len(args) > 0 {
				return cli.ExtraArgument(args[0])
			}
			return a.runTest(ctx, env, asJSON)
		},
	}
}

// testReport is the `test --json` document; the field order is the contract (§3.2).
type testReport struct {
	SchemaVersion int        `json:"schemaVersion"`
	Steps         []testStep `json:"steps"`
	Failed        int        `json:"failed"`
}

// testStep is one thing `test` tried, and how it went.
type testStep struct {
	Step   string `json:"step"`   // "sound"
	Sound  string `json:"sound"`  // the Sound's name
	Result string `json:"result"` // "played", "beep", "bell" or "failed"
	Method string `json:"method"` // the player that made a sound; "" when none did
	Code   string `json:"code"`   // "" when the Sound played

	reason string // why it failed, in the user's words; text output only
}

func (a *Alerter) runTest(ctx context.Context, env cli.Env, asJSON bool) error {
	players := a.deps.Players(env)
	report := testReport{SchemaVersion: 1}
	// A failed write below means stdout was closed (`| head -1`): not an error (SPEC-001 EC-17).
	for _, s := range sound.BuiltIns() {
		step := testSound(ctx, players, s, env.Dirs.Cache)
		if err := ctx.Err(); err != nil {
			return err // Ctrl+C
		}
		report.Steps = append(report.Steps, step)
		if step.Code != "" {
			report.Failed++
		}
		// Text comes line by line, as each Sound ends: the user is listening along.
		switch {
		case asJSON:
		case step.Code == "":
			fmt.Fprintf(env.Stdout, "Sound \"%s\"  played with %s\n", step.Sound, step.Method)
		default:
			fmt.Fprintf(env.Stdout, "Sound \"%s\"  not played: %s (%s)\n", step.Sound, step.reason, step.Code)
		}
	}
	switch {
	case asJSON:
		_ = json.NewEncoder(env.Stdout).Encode(report)
	case len(players) == 0 && runtime.GOOS == "linux":
		fmt.Fprintln(env.Stdout, "Install one of: pw-play (PipeWire), paplay (PulseAudio), aplay (ALSA)")
	}

	exit := exitSomeFailed
	switch report.Failed {
	case 0:
		return nil
	case len(report.Steps):
		exit = exitAllFailed
	}
	return &cli.Error{
		Code:    codeTestFailed,
		Exit:    exit,
		Message: fmt.Sprintf("%d of %d test steps failed", report.Failed, len(report.Steps)),
	}
}

// testSound plays s as an Alert would. With no usable player, the terminal bell stands in, and
// the step still fails: the user asked to hear the Sound.
func testSound(ctx context.Context, players []Player, s Sound, cacheDir string) testStep {
	step := testStep{Step: "sound", Sound: s.Name}
	if len(players) == 0 {
		step.Result, step.Code, step.reason = "failed", codeNoPlayer, "no usable player"
		if ringBell() {
			step.Result = "bell"
		}
		return step
	}
	r := sound.Play(ctx, players, s, cacheDir)
	step.Method, step.Code = r.Player, r.Code
	switch {
	case r.Code == "":
		step.Result = "played"
	case r.Outcome == sound.OutcomeBeep:
		step.Result, step.reason = "beep", "Windows played its default beep instead"
	case r.Code == platform.CodeDeadline:
		step.Result, step.reason = "failed", "the player didn't finish in time"
	case errors.Is(r.Err, sound.ErrCache):
		step.Result, step.reason = "failed", "its file couldn't be written to AgentBell's cache folder"
	default:
		step.Result, step.reason = "failed", "every player failed"
	}
	return step
}

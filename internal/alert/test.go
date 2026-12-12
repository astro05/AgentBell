// SPDX-License-Identifier: MIT

package alert

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"runtime"
	"slices"

	"github.com/astro05/AgentBell/internal/alert/desktop"
	"github.com/astro05/AgentBell/internal/alert/sound"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
)

// The codes `test` reports (SPEC-Alert-001 §4.2), and its exit codes (§3.2).
const (
	codeTestFailed = "E_TEST_FAILED"

	exitAllFailed  = 1
	exitSomeFailed = 3
)

func (a *Alerter) testCommand() cli.Command {
	var o testOptions
	return cli.Command{
		Name:    "test",
		Summary: "Play each Sound and show a Desktop notification, to check that alerts work here",
		Usage: `Usage: agentbell test [--no-sound] [--no-notification] [--json]

Plays each Sound in turn and says how it was played, or why it wasn't: the
built-in Sounds, then each Sound file the configuration names. Then shows a
sample Desktop notification, also when Desktop notifications are off.

Flags:
  --no-sound          leave out the Sounds
  --no-notification   leave out the Desktop notification
  --json              print one JSON document instead of text

Exit codes: 0 when every step worked, 3 when some failed, 1 when all failed.
`,
		Flags: func(fs *flag.FlagSet) {
			fs.BoolVar(&o.noSound, "no-sound", false, "")
			fs.BoolVar(&o.noNotification, "no-notification", false, "")
			fs.BoolVar(&o.asJSON, "json", false, "")
		},
		Run: func(ctx context.Context, env cli.Env, args []string) error {
			switch {
			case len(args) > 0:
				return cli.ExtraArgument(args[0])
			case o.noSound && o.noNotification:
				return cli.UsageError("--no-sound and --no-notification together leave nothing to test")
			}
			return a.runTest(ctx, env, o)
		},
	}
}

// testOptions are the flags of `test`.
type testOptions struct {
	noSound, noNotification, asJSON bool
}

// testReport is the `test --json` document; the field order is the contract (§3.2).
type testReport struct {
	SchemaVersion int        `json:"schemaVersion"`
	Steps         []testStep `json:"steps"`
	Failed        int        `json:"failed"`
}

// testStep is one thing `test` tried, and how it went.
type testStep struct {
	Step   string `json:"step"`   // "sound" or "notification"
	Sound  string `json:"sound"`  // the Sound's name: "chime", "bell", or a file's path; "" for the notification
	Result string `json:"result"` // "played", "beep", "bell", "shown" or "failed"
	Method string `json:"method"` // the player that made a sound, or the notifier that showed the notification; "" when none did
	Code   string `json:"code"`   // "" when the step worked

	reason string // why it failed, in the user's words; text output only
}

func (a *Alerter) runTest(ctx context.Context, env cli.Env, o testOptions) error {
	asJSON := o.asJSON
	var players []Player
	// The steps, in order (§3.2): the built-in Sounds, the files the user chose, the notification.
	var steps []func() testStep
	var files []string
	if !o.noSound {
		players = a.deps.Players(env)
		for _, s := range sound.BuiltIns() {
			steps = append(steps, func() testStep { return testSound(ctx, players, s, env.Dirs.Cache) })
		}
		files = chosenFiles(env)
	}
	for _, path := range files {
		steps = append(steps, func() testStep {
			s, err := sound.File(path)
			if err != nil {
				step := testStep{Step: "sound", Sound: path, Result: "failed", Code: sound.CodeSoundFile, reason: "the file can't be used"}
				if coded := (*sound.Error)(nil); errors.As(err, &coded) {
					step.reason = coded.Err.Error()
				}
				return step
			}
			return testSound(ctx, players, s, env.Dirs.Cache)
		})
	}
	if !o.noNotification {
		steps = append(steps, func() testStep { return a.testNotification(ctx, env) })
	}

	report := testReport{SchemaVersion: 1}
	// A failed write below means stdout was closed (`| head -1`): not an error (SPEC-001 EC-17).
	for _, run := range steps {
		step := run()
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
		case step.Step == stepNotification && step.Code == "":
			fmt.Fprintf(env.Stdout, "Desktop notification  shown with %s\n", step.Method)
		case step.Step == stepNotification:
			fmt.Fprintf(env.Stdout, "Desktop notification  not shown: %s (%s)\n", step.reason, step.Code)
		case step.Code == "":
			fmt.Fprintf(env.Stdout, "Sound \"%s\"  played with %s\n", step.Sound, step.Method)
		default:
			fmt.Fprintf(env.Stdout, "Sound \"%s\"  not played: %s (%s)\n", step.Sound, step.reason, step.Code)
		}
	}
	if asJSON {
		_ = json.NewEncoder(env.Stdout).Encode(report)
	} else {
		// The sample was shown whatever the setting says (D10): an Alert shows none until it is on.
		if !o.noNotification && !env.Config.DesktopNotification.Enabled {
			fmt.Fprintln(env.Stdout, "Desktop notifications are off. Turn them on with: agentbell config set desktopNotification.enabled true")
		}
		if !o.noSound && len(players) == 0 && runtime.GOOS == "linux" {
			fmt.Fprintln(env.Stdout, "Install one of: pw-play (PipeWire), paplay (PulseAudio), aplay (ALSA)")
		}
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

// chosenFiles returns the Sound files the configuration names (sound.default, then the Events'
// own, in the order done, waiting, error), each once.
func chosenFiles(env cli.Env) []string {
	// An Event without a Sound of its own names the default one again, which is listed once.
	refs := []string{string(env.Config.Sound.Default)}
	for _, e := range []Event{EventDone, EventWaiting, EventError} {
		refs = append(refs, soundRef(env, e))
	}
	var files []string
	for _, ref := range refs {
		if _, builtIn := sound.BuiltIn(ref); !builtIn && !slices.Contains(files, ref) {
			files = append(files, ref)
		}
	}
	return files
}

const stepNotification = "notification"

// testNotification shows the sample Desktop notification as an Alert would show one, within the
// time an Alert has.
func (a *Alerter) testNotification(ctx context.Context, env cli.Env) testStep {
	ctx, cancel := context.WithTimeout(ctx, a.deadline)
	defer cancel()
	notifiers := a.deps.Notifiers(env)
	// The sample names the Origin of the place test runs in, as an Alert from there would.
	title, body := desktop.Text(desktop.Test, "", a.originOf(env, "").shown(), "")
	shown := desktop.Show(ctx, notifiers, Notification{Title: title, Body: body})
	step := testStep{Step: stepNotification, Result: "shown", Method: shown.Notifier, Code: shown.Code}
	switch {
	case shown.Code == "":
	case len(notifiers) == 0:
		step.Result, step.reason = "failed", "no usable notifier"
	case shown.Code == platform.CodeDeadline:
		step.Result, step.reason = "failed", "the notifier didn't finish in time"
	default:
		step.Result, step.reason = "failed", "every notifier failed"
	}
	return step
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

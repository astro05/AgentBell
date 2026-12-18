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
	"strings"

	"github.com/astro05/AgentBell/internal/alert/desktop"
	"github.com/astro05/AgentBell/internal/alert/sound"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/cli/ui"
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
		Group:   cli.GroupAlerts,
		Summary: "Play each Sound and show a Desktop notification, to check that alerts work here",
		Usage: `Usage: agentbell test [--no-sound | --sound <sound>] [--no-notification] [--json]

Plays each Sound in turn and says how it was played, or why it wasn't: chime
and bell, then each other Sound the configuration names. Then shows a sample
Desktop notification, also when Desktop notifications are off.

Flags:
  --no-sound          leave out the Sounds
  --sound <sound>     play this Sound only: chime, bell, ping, blip, trill,
                      knock, wood, or the full path of a .wav file
  --no-notification   leave out the Desktop notification
  --json              print one JSON document instead of text

Exit codes: 0 when every step worked, 3 when some failed, 1 when all failed.
`,
		Flags: func(fs *flag.FlagSet) {
			fs.BoolVar(&o.noSound, "no-sound", false, "")
			fs.BoolVar(&o.noNotification, "no-notification", false, "")
			fs.StringVar(&o.only, "sound", "", "")
			fs.BoolVar(&o.asJSON, "json", false, "")
		},
		Run: func(ctx context.Context, env cli.Env, args []string) error {
			switch {
			case len(args) > 0:
				return cli.ExtraArgument(args[0])
			case o.noSound && o.noNotification:
				return cli.UsageError("--no-sound and --no-notification together leave nothing to test")
			case o.only != "" && o.noSound:
				return cli.UsageError("--sound and --no-sound can't go together")
			case o.only != "" && !soundRefValid(o.only):
				return cli.UsageError(fmt.Sprintf("--sound %s: give %s, or the full path of a .wav file", o.only, strings.Join(sound.Names(), ", ")))
			}
			return a.runTest(ctx, env, o)
		},
	}
}

// testOptions are the flags of `test`.
type testOptions struct {
	noSound, noNotification, asJSON bool
	only                            string // --sound: the one Sound to play (0.11.0)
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
	// The steps, in order (§3.2): the Event default Sounds, the other Sounds the user chose
	// (built-in or a file), the notification.
	// Each has its label in the table, known before any step runs (D17).
	type plannedStep struct {
		label string
		run   func() testStep
	}
	var steps []plannedStep
	var files []string
	if !o.noSound {
		players = a.deps.Players(env)
		names := []string{sound.Chime, sound.Bell}
		files = chosenFiles(env)
		if o.only != "" {
			names, files = nil, []string{o.only}
		}
		for _, name := range names {
			s, _ := sound.BuiltIn(name)
			steps = append(steps, plannedStep{soundLabel(s.Name), func() testStep { return testSound(ctx, players, s, env.Dirs.Cache, a.bell) }})
		}
	}
	for _, path := range files {
		if s, ok := sound.BuiltIn(path); ok { // a short built-in Sound (0.11.0)
			steps = append(steps, plannedStep{soundLabel(s.Name), func() testStep { return testSound(ctx, players, s, env.Dirs.Cache, a.bell) }})
			continue
		}
		steps = append(steps, plannedStep{soundLabel(path), func() testStep {
			s, err := sound.File(path)
			if err != nil {
				step := testStep{Step: "sound", Sound: path, Result: "failed", Code: sound.CodeSoundFile, reason: "the file can't be used"}
				if coded := (*sound.Error)(nil); errors.As(err, &coded) {
					step.reason = coded.Err.Error()
				}
				return step
			}
			return testSound(ctx, players, s, env.Dirs.Cache, a.bell)
		}})
	}
	if !o.noNotification {
		steps = append(steps, plannedStep{notificationLabel, func() testStep { return a.testNotification(ctx, env) }})
	}

	st := env.Style()
	var table *ui.Stream
	if !asJSON {
		labels := make([]string, len(steps))
		for i, p := range steps {
			labels[i] = p.label
		}
		table = st.StreamTable(env.Stdout, []string{"Step", "Result", "With"}, testWidths(labels, st.Width))
	}
	report := testReport{SchemaVersion: 1}
	var failed []string // the lines under the table, one per failed step
	// A failed write below means stdout was closed (`| head -1`): not an error (SPEC-001 EC-17).
	for _, p := range steps {
		step := p.run()
		if err := ctx.Err(); err != nil {
			if table != nil {
				_ = table.Close() // the box is closed before the interrupt is said
			}
			return err // Ctrl+C
		}
		report.Steps = append(report.Steps, step)
		if step.Code != "" {
			report.Failed++
			failed = append(failed, failureLine(st, p.label, step))
		}
		// Each row is written as its step ends: the user is listening along.
		if table != nil {
			with := step.Method
			if with == "" || step.Code != "" {
				with = "—"
			}
			_ = table.Row(p.label, resultCell(st, step), with)
		}
	}
	if asJSON {
		_ = json.NewEncoder(env.Stdout).Encode(report)
	} else {
		_ = table.Close()
		for _, line := range failed {
			_, _ = fmt.Fprint(env.Stdout, line)
		}
		// The sample was shown whatever the setting says (D10): an Alert shows none until it is on.
		if !o.noNotification && !env.Config.DesktopNotification.Enabled {
			_, _ = fmt.Fprintln(env.Stdout, st.Mark(ui.MarkInfo)+" Desktop notifications are off. Turn them on with: agentbell config set desktopNotification.enabled true")
		}
		if !o.noSound && len(players) == 0 && runtime.GOOS == "linux" {
			_, _ = fmt.Fprintln(env.Stdout, st.Mark(ui.MarkInfo)+" Install one of: pw-play (PipeWire), paplay (PulseAudio), aplay (ALSA)")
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

// The labels of the steps in `test`'s table (§3.2).
const notificationLabel = "Desktop notification"

// soundLabel is a Sound step's label: Sound "chime", Sound "/x/a.wav".
func soundLabel(name string) string { return `Sound "` + name + `"` }

// The widths of `test`'s Result and With columns (D17): With holds the longest player or notifier
// name, "powershell.exe" (WSL). What a row takes besides its three columns: a space each side of
// each, and four bars.
const (
	testResultWidth = 12
	testWithWidth   = 14
	testFrame       = 3*2 + 4
	testMinStep     = 12 // D16: a narrowed column keeps at least this much
)

// testWidths are the widths of `test`'s columns, fixed before the first step (D17): Step as wide
// as its longest label, narrowed to fit a terminal of width columns (a longer path wraps in it).
func testWidths(labels []string, width int) []int {
	step := ui.Cells("Step")
	for _, label := range labels {
		step = max(step, ui.Cells(label))
	}
	if room := width - testResultWidth - testWithWidth - testFrame; width > 0 && step > room {
		step = max(room, testMinStep)
	}
	return []int{step, testResultWidth, testWithWidth}
}

// failureLine is the line under the table of a failed step: "  ✗ <step>  <reason> (<code>)",
// wrapped to the terminal with its further lines under the step (D16).
func failureLine(st ui.Style, label string, step testStep) string {
	const indent = "    " // "  ✗ "
	text := fmt.Sprintf("%s  %s (%s)", label, step.reason, step.Code)
	if st.Width > len(indent) {
		text = strings.ReplaceAll(ui.Wrap(text, st.Width-len(indent)), "\n", "\n"+indent)
	}
	return "  " + st.Mark(ui.MarkProblem) + " " + text + "\n"
}

// resultCell is a step's result in the table: its mark and what happened.
func resultCell(st ui.Style, step testStep) string {
	switch {
	case step.Code == "" && step.Step == stepNotification:
		return st.Mark(ui.MarkOK) + " shown"
	case step.Code == "":
		return st.Mark(ui.MarkOK) + " played"
	case step.Step == stepNotification:
		return st.Mark(ui.MarkProblem) + " not shown"
	case step.Result == "beep":
		return st.Mark(ui.MarkProblem) + " beep only"
	case step.Result == "bell":
		return st.Mark(ui.MarkProblem) + " bell only"
	default:
		return st.Mark(ui.MarkProblem) + " not played"
	}
}

// chosenFiles returns the Sounds the configuration names (sound.default, then the Events' own, in
// the order done, waiting, error), each once, but for chime and bell, which test always plays: Sound
// files and the short built-in Sounds.
func chosenFiles(env cli.Env) []string {
	// An Event without a Sound of its own names the default one again, which is listed once.
	refs := []string{string(env.Config.Sound.Default)}
	for _, e := range []Event{EventDone, EventWaiting, EventError} {
		refs = append(refs, soundRef(env, e))
	}
	var files []string
	for _, ref := range refs {
		if ref != sound.Chime && ref != sound.Bell && !slices.Contains(files, ref) {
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
func testSound(ctx context.Context, players []Player, s Sound, cacheDir string, bell func() bool) testStep {
	step := testStep{Step: "sound", Sound: s.Name}
	if len(players) == 0 {
		step.Result, step.Code, step.reason = "failed", codeNoPlayer, "no usable player"
		if bell() {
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

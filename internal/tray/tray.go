// SPDX-License-Identifier: MIT

// Package tray is the Tray: an icon in the OS tray whose colour and badge show the Agents, and
// whose menu, the Card, lists their Sessions and leads to them (SPEC-Tray-001). It runs as a
// process of its own, started by `agentbell tray`, at sign-in, or by the First setup (TurnOn), and
// reads what `notify` writes.
package tray

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/applog"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/cli/ui"
	"github.com/astro05/AgentBell/internal/platform"
	"github.com/astro05/AgentBell/internal/tray/activator"
	"github.com/astro05/AgentBell/internal/tray/focus"
	"github.com/astro05/AgentBell/internal/tray/host"
)

// Level and Result are Go to's: the focus package declares them, next to the methods.
type (
	Level  = focus.Level
	Result = focus.Result
)

// The levels of Go to.
const (
	LevelPane   = focus.LevelPane
	LevelWindow = focus.LevelWindow
	LevelApp    = focus.LevelApp
	LevelNone   = focus.LevelNone
)

// GoTo brings the Session's pane, window or app to the front. It never blocks longer than 5 s.
func GoTo(ctx context.Context, env cli.Env, s alert.Session) Result {
	return focus.GoTo(ctx, env.Getenv, s)
}

// Deps is what cmd/agentbell hands the Tray; tests give their own.
type Deps struct {
	Host  func() host.Host                                               // the OS tray; nil: host.New
	GoTo  func(ctx context.Context, env cli.Env, s alert.Session) Result // nil: GoTo
	Start func(argv []string) error                                      // starts the detached Tray; nil: platform.StartDetached
	Exe   func() (string, error)                                         // this program; nil: os.Executable
	GOOS  string                                                         // nil: runtime.GOOS
	// Doctor starts what Run doctor shows (D11); nil: the OS's terminal.
	Doctor func(env cli.Env, exe string) error
	// Update starts what Update AgentBell shows (D18); nil: the OS's terminal running
	// update --pause.
	Update func(env cli.Env, exe string) error
	// Run runs argv, at most 60 s, and gives its standard output: the status and setup that
	// Settings › Agents runs (D17); nil: platform.RunBounded.
	Run func(ctx context.Context, argv []string) ([]byte, error)
	// LookPath finds a program: VS Code's command line, for Settings › VS Code terminal tabs
	// (D22); nil: exec.LookPath.
	LookPath func(string) (string, error)
	// Activate takes the clicks on AgentBell's Windows notifications straight from Windows,
	// handing each one's launch arguments to h until stop (D24); nil: activator.Serve.
	Activate func(h func(args string)) (stop func(), err error)
	// Latest gives the tag of a release newer than this program, "" for none: what the Update
	// notice asks while update.check is on (D29; SPEC-Distribution-001 D25); nil: never asked.
	Latest func(ctx context.Context, env cli.Env) string
	// Notify shows a Desktop notification that belongs to no Session: the Update notice's
	// (D29); nil: none is shown.
	Notify func(ctx context.Context, env cli.Env, title, body string)
}

// Tray holds the Tray's commands.
type Tray struct{ deps Deps }

// New returns a Tray that uses d.
func New(d Deps) *Tray {
	if d.Host == nil {
		d.Host = host.New
	}
	if d.GoTo == nil {
		d.GoTo = GoTo
	}
	if d.Start == nil {
		d.Start = func(argv []string) error { return platform.StartDetached(argv, nil) }
	}
	if d.Exe == nil {
		d.Exe = os.Executable
	}
	if d.GOOS == "" {
		d.GOOS = runtime.GOOS
	}
	t := &Tray{deps: d}
	if t.deps.Doctor == nil {
		t.deps.Doctor = func(env cli.Env, exe string) error { return runDoctor(env, t.deps.GOOS, exe, osDoctor) }
	}
	if t.deps.Update == nil {
		t.deps.Update = func(env cli.Env, exe string) error { return runUpdate(env, t.deps.GOOS, exe, osDoctor) }
	}
	if t.deps.Run == nil {
		t.deps.Run = runBounded
	}
	if t.deps.LookPath == nil {
		t.deps.LookPath = exec.LookPath
	}
	if t.deps.Activate == nil {
		t.deps.Activate = activator.Serve
	}
	return t
}

// Commands returns the commands the Tray adds: tray and go.
func (t *Tray) Commands() []cli.Command { return []cli.Command{t.trayCommand(), t.goCommand()} }

// The log's command names (§3.2).
const (
	cmdTray = "tray"
	cmdGo   = "go"
)

func (t *Tray) trayCommand() cli.Command {
	var foreground, stopIt, asJSON bool
	var autostartTo string
	return cli.Command{
		Name:    "tray",
		Group:   cli.GroupAlerts,
		Summary: "Show your agents in the system tray: running, waiting, done",
		Usage: `Usage: agentbell tray [--stop | --autostart on|off | --json]

Starts the AgentBell tray: an icon whose colour shows whether an agent is
running (blue) or waiting for you (amber), and a menu that lists your agents'
sessions. Click a session to go to its terminal or editor. The tray runs until
you quit it, stop it, or log out.

Flags:
  --stop              stop the running tray
  --autostart on|off  start the tray when you log in, or no longer
  --foreground        run the tray in this process (what the login entry runs)
  --json              print whether the tray runs, as one JSON document
`,
		Flags: func(fs *flag.FlagSet) {
			fs.BoolVar(&foreground, "foreground", false, "")
			fs.BoolVar(&stopIt, "stop", false, "")
			fs.BoolVar(&asJSON, "json", false, "")
			fs.StringVar(&autostartTo, "autostart", "", "")
		},
		Run: func(ctx context.Context, env cli.Env, args []string) error {
			if len(args) > 0 {
				return cli.ExtraArgument(args[0])
			}
			n := 0
			for _, set := range []bool{foreground, stopIt, asJSON, autostartTo != ""} {
				if set {
					n++
				}
			}
			if n > 1 {
				return cli.UsageError("--foreground, --stop, --autostart and --json go one at a time")
			}
			switch {
			case foreground:
				return t.runForeground(ctx, env)
			case stopIt:
				return t.stopCommand(ctx, env)
			case autostartTo != "":
				return t.autostartCommand(env, autostartTo)
			case asJSON:
				return t.stateCommand(env)
			}
			return t.startCommand(ctx, env)
		},
	}
}

// startCommand starts the Tray as a detached process and waits for its heartbeat (D2).
func (t *Tray) startCommand(ctx context.Context, env cli.Env) error {
	st := env.Style()
	if Running(env.Dirs) {
		_, _ = fmt.Fprintln(env.Stdout, st.Mark(ui.MarkInfo)+" The AgentBell tray is already running.")
		return nil
	}
	exe, err := t.deps.Exe()
	if err == nil {
		err = t.deps.Start([]string{exe, "tray", "--foreground"})
	}
	if err != nil {
		return &cli.Error{Code: platform.CodeProcessStart, Exit: 1, Message: "the AgentBell tray can't be started: " + err.Error()}
	}
	switch err := waitStarted(ctx, env); {
	case errors.Is(err, host.ErrUnavailable):
		return &cli.Error{Code: CodeUnavailable, Exit: 1,
			Message: host.ErrUnavailable.Error() + " (the tray didn't start; run 'agentbell tray --foreground' to see why)"}
	case err != nil:
		return err
	}
	_, _ = fmt.Fprintln(env.Stdout, st.Mark(ui.MarkOK)+" The AgentBell tray is running.")
	return nil
}

// waitStarted waits up to startWait for the heartbeat of a Tray just started: nil once it beats,
// host.ErrUnavailable when none came (no tray on this desktop), or the context's error.
func waitStarted(ctx context.Context, env cli.Env) error {
	deadline := time.Now().Add(startWait)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		if Running(env.Dirs) {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return host.ErrUnavailable
}

// TurnOn turns the Tray on, as the first setup does (REQ-Setup-001 D3): it writes the entry that
// starts the Tray at sign-in (D13) and starts the Tray now, unless one runs. When the Tray can't
// start, for there is no tray on this desktop (host.ErrUnavailable) or the start failed, the entry
// is removed again and that error returned; an entry that can't be written is an AutostartError.
func (t *Tray) TurnOn(ctx context.Context, env cli.Env) error {
	exe, err := t.deps.Exe()
	if err != nil {
		return err
	}
	entry := autostartFor(t.deps.GOOS, env)
	if err := entry.set(exe); err != nil {
		return autostartError(err)
	}
	if Running(env.Dirs) {
		return nil
	}
	err = t.deps.Start([]string{exe, "tray", "--foreground"})
	if err == nil {
		err = waitStarted(ctx, env)
	}
	if err != nil {
		_ = entry.remove()
		return err
	}
	return nil
}

// Restart stops the running Tray and starts the one of exe, detached, waiting for its heartbeat:
// what `update` does after it has swapped the program (SPEC-Distribution-001 D17).
func Restart(ctx context.Context, env cli.Env, exe string) error {
	if err := Stop(ctx, env.Dirs); err != nil {
		return err
	}
	if err := platform.StartDetached([]string{exe, "tray", "--foreground"}, nil); err != nil {
		return err
	}
	deadline := time.Now().Add(startWait)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		if Running(env.Dirs) {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return errors.New("the new tray didn't start")
}

func (t *Tray) stopCommand(ctx context.Context, env cli.Env) error {
	st := env.Style()
	err := stop(ctx, env.Dirs)
	var stopErr *StopError
	switch {
	case errors.Is(err, errNotRunning):
		_, _ = fmt.Fprintln(env.Stdout, st.Mark(ui.MarkInfo)+" The AgentBell tray isn't running.")
		return nil
	case errors.As(err, &stopErr):
		return &cli.Error{Code: CodeStop, Exit: 1, Message: err.Error()}
	case err != nil:
		return err
	}
	_, _ = fmt.Fprintln(env.Stdout, st.Mark(ui.MarkOK)+" The AgentBell tray stopped.")
	return nil
}

func (t *Tray) autostartCommand(env cli.Env, to string) error {
	if to != "on" && to != "off" {
		return cli.UsageError(fmt.Sprintf("--autostart takes on or off, not %q", to))
	}
	entry := autostartFor(t.deps.GOOS, env)
	st := env.Style()
	if to == "off" {
		if err := entry.remove(); err != nil {
			return &cli.Error{Code: CodeAutostartWrite, Exit: 1, Message: autostartError(err).Error()}
		}
		_, _ = fmt.Fprintln(env.Stdout, st.Mark(ui.MarkOK)+" The tray no longer starts when you log in.")
		return nil
	}
	exe, err := t.deps.Exe()
	if err == nil {
		err = entry.set(exe)
	}
	if err != nil {
		return &cli.Error{Code: CodeAutostartWrite, Exit: 1, Message: autostartError(err).Error()}
	}
	_, _ = fmt.Fprintln(env.Stdout, st.Mark(ui.MarkOK)+" The tray starts when you log in.")
	return nil
}

// stateReport is the `tray --json` document; the field order is the contract (§3.2).
type stateReport struct {
	SchemaVersion int    `json:"schemaVersion"`
	Running       bool   `json:"running"`
	PID           int    `json:"pid"`
	Version       string `json:"version"`
	Autostart     bool   `json:"autostart"`
}

func (t *Tray) stateCommand(env cli.Env) error {
	r := stateReport{SchemaVersion: 1, Autostart: autostartFor(t.deps.GOOS, env).exists()}
	if i, ok := readInstance(env.Dirs); ok && i.live() {
		r.Running, r.PID, r.Version = true, i.proc.PID, i.version
	}
	return json.NewEncoder(env.Stdout).Encode(r)
}

// logRecord writes one record of the Tray or of go. It never holds a project, folder or
// terminal (INV-05).
func logRecord(env cli.Env, cmd, agent, outcome, code string) {
	logTook(env, cmd, agent, outcome, code, 0)
}

// logTook is logRecord with how long the step took: Go to's, for its records.
func logTook(env cli.Env, cmd, agent, outcome, code string, took time.Duration) {
	level := applog.Info
	if code != "" {
		level = applog.Error
	}
	env.Log.Write(applog.Record{Level: level, Cmd: cmd, Agent: agent, Outcome: outcome, Code: code, DurationMs: took.Milliseconds()})
}

func (t *Tray) goCommand() cli.Command {
	var asJSON, embedding bool
	return cli.Command{
		Name:    "go",
		Group:   cli.GroupAgents,
		Summary: "Bring an agent's terminal or editor to the front",
		Usage: `Usage: agentbell go <session> [--json]

Brings the terminal pane, window or app of an agent's session to the front.
<session> is a session key, as the tray and 'agentbell:go?session=<key>' links
(the target of a clicked notification on Windows) name it.

Flags:
  --json   print one JSON document instead of text
`,
		Flags: func(fs *flag.FlagSet) {
			fs.BoolVar(&asJSON, "json", false, "")
			// Windows adds -Embedding when it starts go for a clicked notification while no Tray
			// serves the activator (D24); go then takes that click itself.
			fs.BoolVar(&embedding, "Embedding", false, "")
		},
		Run: func(ctx context.Context, env cli.Env, args []string) error {
			if embedding && len(args) == 0 {
				arg, err := t.takeClick(ctx)
				if err != nil {
					logRecord(env, cmdGo, "", "failed", CodeNoClick)
					return &cli.Error{Code: CodeNoClick, Exit: 1, Message: err.Error()}
				}
				args = []string{arg}
			}
			switch {
			case len(args) == 0:
				return cli.UsageError("go needs the session to go to")
			case len(args) > 1:
				return cli.ExtraArgument(args[1])
			}
			key, ok := ParseTarget(args[0])
			if !ok {
				return cli.UsageError(fmt.Sprintf("%q is not a session key or an agentbell:go link", args[0]))
			}
			s, found := alert.ReadSession(env.Dirs, key)
			if !found {
				return &cli.Error{Code: CodeNotFound, Exit: 1, Message: "no agent session " + key + "; it may have ended"}
			}
			began := time.Now()
			r := t.deps.GoTo(ctx, env, s)
			code := ""
			if r.Level == LevelNone {
				code = CodeGoNone
			}
			logTook(env, cmdGo, s.Agent, "go:"+string(r.Level), code, time.Since(began))
			if asJSON {
				_ = json.NewEncoder(env.Stdout).Encode(goReport{SchemaVersion: 1, Session: key, Level: string(r.Level), Method: r.Method})
			}
			if r.Level == LevelNone {
				msg := fmt.Sprintf("agentbell: can't bring %s forward here (%s) (%s)", who(s), whyNone(s, r), CodeGoNone)
				_, _ = fmt.Fprintln(env.Stderr, env.ErrStyle().Error(msg))
				return cli.ExitCode(1)
			}
			if !asJSON {
				_, _ = fmt.Fprintf(env.Stdout, "%s %s: %s\n", env.Style().Mark(ui.MarkOK), who(s), levelText(s, r))
			}
			return nil
		},
	}
}

// clickWait is how long go -Embedding waits for Windows to hand it the click it was started for.
var clickWait = 10 * time.Second

// takeClick serves the activator until Windows hands it a click, and gives that click's launch
// arguments (D24).
func (t *Tray) takeClick(ctx context.Context) (string, error) {
	clicks := make(chan string, 1)
	stop, err := t.deps.Activate(func(args string) {
		select {
		case clicks <- args:
		default:
		}
	})
	if err != nil {
		return "", fmt.Errorf("can't take the notification's click: %w", err)
	}
	defer stop()
	wait := time.NewTimer(clickWait)
	defer wait.Stop()
	select {
	case args := <-clicks:
		return args, nil
	case <-wait.C:
		return "", errors.New("no notification click came within " + clickWait.String())
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// goReport is the `go --json` document.
type goReport struct {
	SchemaVersion int    `json:"schemaVersion"`
	Session       string `json:"session"`
	Level         string `json:"level"`
	Method        string `json:"method"`
}

// who names a Session: its Agent and project.
func who(s alert.Session) string {
	name := s.AgentName
	if name == "" {
		name = s.Agent
	}
	if s.Project != "" {
		name += " · " + s.Project
	}
	return name
}

// whyNone is what E_GO_NONE says: the terminal and the OS's reason.
func whyNone(s alert.Session, r Result) string {
	terminal := s.Terminal
	if terminal == "" {
		terminal = s.App
	}
	if terminal == "" {
		terminal = "no known terminal"
	}
	if r.Reason == "" {
		return terminal
	}
	return terminal + ", " + r.Reason
}

// levelText is what `go` says it reached.
func levelText(s alert.Session, r Result) string {
	switch r.Level {
	case LevelPane:
		return "brought to the front"
	case LevelWindow:
		return "window brought to the front"
	}
	app := s.Terminal
	if app == "" {
		app = s.App
	}
	if app == "" {
		app = "its app"
	}
	return app + " brought to the front; find the tab yourself"
}

// ParseTarget reads go's argument: a Session key, or the URL a clicked Windows notification
// passes, agentbell:go?session=<key> (nothing else: EC-17).
func ParseTarget(arg string) (key string, ok bool) {
	if alert.IsSessionKey(arg) {
		return arg, true
	}
	rest, ok := strings.CutPrefix(arg, "agentbell:go?session=")
	if !ok || !alert.IsSessionKey(rest) {
		return "", false
	}
	return rest, true
}

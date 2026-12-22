// SPDX-License-Identifier: MIT

// Command agentbell gives an Alert when an AI coding Agent finishes its turn, needs the user,
// or stops on an error.
package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/alert/desktop"
	"github.com/astro05/AgentBell/internal/alert/sound"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/phone"
	"github.com/astro05/AgentBell/internal/platform"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/tray"
	"github.com/astro05/AgentBell/internal/update"
)

// Set by release builds with -ldflags -X (SPEC-Distribution-001 D3); empty in development builds.
var version, commit, date string

func main() {
	// A request to end (Ctrl+C, a closed terminal, a logout) ends the context and not the process:
	// the command stops what it started, a player for one, and then exits (SPEC-Alert-001 INV-03).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	// A reader that goes away early (`agentbell config list | head -1`) is not an error: without
	// this, the first write to the closed pipe would end the process with SIGPIPE (SPEC-001 EC-17).
	// The signal is taken and dropped, not ignored: an ignored signal stays ignored in every
	// program AgentBell starts, and a player or a wrapped command must keep its own behaviour.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	// A Windows update or reinstall leaves the copy that was running as agentbell.exe.old.
	update.CleanupOld()
	known := agents()
	mappers := make([]alert.EventMapper, len(known))
	for i, in := range known {
		mappers[i] = in
	}
	phones := phone.New(phone.Deps{})
	alerter := alert.New(alert.Deps{Mappers: mappers, Players: players, Notifiers: notifiers, Host: host, Phone: phoneAlert(phones)})
	tr := tray.New(tray.Deps{Latest: update.Latest(update.Deps{}), Notify: trayNotice})
	installer := setup.New(setup.Deps{
		Integrations:          known,
		System:                system,
		Hook:                  hook,
		RemoveAppRegistration: removeAppRegistration,
		StopTray:              stopTray,
		RemoveAutostart:       removeAutostart,
		TurnOnTray:            turnOnTray(tr),
		TurnOnPhone:           phones.TurnOn,
		Dispatch:              dispatcher(alerter),
	})
	commands := append(alerter.Commands(), phones.Commands()...)
	commands = append(commands, installer.Commands()...)
	commands = append(commands, tr.Commands()...)
	commands = append(commands, cli.Doctor(alerter.DoctorSection, phones.DoctorSection, installer.DoctorSection, tr.DoctorSection), update.Command(update.Deps{
		TrayRunning: func(env cli.Env) bool { return tray.Running(env.Dirs) },
		RestartTray: tray.Restart,
	}))
	code := cli.Run(ctx, commands, os.Args[1:], cli.Env{
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Getenv: os.Getenv,
		Now:    clock(),
		Build:  cli.BuildInfo{Version: buildVersion(version, debug.ReadBuildInfo), Commit: commit, Date: date},
	})
	stop()
	os.Exit(code)
}

// phoneAlert is how an Alert sends its Phone alert (SPEC-Alert-001 D27): the alert module knows
// nothing of the phone module, and gets its sender here.
func phoneAlert(p *phone.Phone) func(ctx context.Context, env cli.Env, a alert.PhoneAlert) (outcome, code string) {
	return func(ctx context.Context, env cli.Env, a alert.PhoneAlert) (string, string) {
		return p.Alert(ctx, env, phone.Kind(a.Event), a.Agent, a.Project)
	}
}

// trayNotice shows a Desktop notification of the Tray's own, the Update notice
// (SPEC-Tray-001 D29), with the notifiers Alerts use.
func trayNotice(ctx context.Context, env cli.Env, title, body string) {
	desktop.Show(ctx, notifiers(env), desktop.Notification{Key: "agentbell-update", Title: title, Body: body})
}

// system returns what Integrations may read of this machine.
func system(env cli.Env) setup.System {
	home, _ := os.UserHomeDir() // "" without one: no Agent's folder is found there
	return setup.NewSystem(runtime.GOOS, home, env.Getenv, agentVersion)
}

// How long an Agent's version command may take (SPEC-Setup-001 D13).
const versionWait = 2 * time.Second

// agentVersion runs an Agent's version command and returns the first line it prints; "" when it
// fails, prints nothing, or takes longer than versionWait.
func agentVersion(ctx context.Context, argv []string) string {
	ctx, cancel := context.WithTimeout(ctx, versionWait)
	defer cancel()
	out := &firstBytes{max: versionLength}
	if code, err := platform.RunBounded(ctx, argv, platform.RunOptions{Stdout: out}); err != nil || code != 0 {
		return ""
	}
	line, _, _ := strings.Cut(strings.TrimSpace(out.kept.String()), "\n")
	// What another program printed goes to the user's terminal only as plain text.
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, line))
}

// The most of a version command's output that is kept: a version is short.
const versionLength = 200

// firstBytes keeps the first max bytes written to it and drops the rest.
type firstBytes struct {
	kept bytes.Buffer
	max  int
}

func (f *firstBytes) Write(p []byte) (int, error) {
	if room := f.max - f.kept.Len(); room > 0 {
		f.kept.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// hook returns how Hooks call this program (SPEC-Setup-001 D6).
func hook(_ cli.Env, sys setup.System) setup.HookCommand {
	running, err := os.Executable()
	if err != nil {
		running = os.Args[0]
	}
	return setup.NewHookCommand(sys.GOOS, running, sys.LookPath, setup.SameFile)
}

// players returns the players that can play a Sound on this machine right now.
func players(env cli.Env) []alert.Player {
	return sound.Select(runtime.GOOS, isWSL(env), env.Getenv, exec.LookPath, os.Stat, filepath.Glob)
}

// notifiers returns the notifiers that can show a Desktop notification on this machine right now.
func notifiers(env cli.Env) []alert.Notifier {
	return desktop.Select(runtime.GOOS, isWSL(env), env.Dirs.State, env.Getenv, exec.LookPath, os.Stat)
}

// isWSL reports whether this is a WSL distribution, where Alerts go to the Windows desktop
// (SPEC-Alert-001 D8).
func isWSL(env cli.Env) bool {
	return runtime.GOOS == "linux" && platform.IsWSL(os.ReadFile, env.Getenv)
}

// host is what the Alert doctor section reads of this machine.
func host(env cli.Env) alert.Host {
	h := alert.Host{GOOS: runtime.GOOS, WSL: isWSL(env), AppID: desktop.AppIDState(), Scheme: desktop.SchemeState()}
	if h.WSL {
		h.PowerShell = platform.HostPowerShell(exec.LookPath, os.Stat)
	}
	return h
}

// SPDX-License-Identifier: MIT

package tray

import (
	"time"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
)

// SetSeams replaces the process table, the kill and the Mute calls for one test; the returned
// function puts the real ones back.
func SetSeams(procOfFn func(int) (platform.Proc, error), aliveFn func(platform.Proc) bool, killFn func(int) error,
	setMuteFn func(platform.Dirs, string, string, time.Time) error, clearMuteFn func(platform.Dirs, string) error) func() {
	p, a, k, s, c := procOf, alive, kill, setMute, clearMute
	if procOfFn != nil {
		procOf = procOfFn
	}
	if aliveFn != nil {
		alive = aliveFn
	}
	if killFn != nil {
		kill = killFn
	}
	if setMuteFn != nil {
		setMute = setMuteFn
	}
	if clearMuteFn != nil {
		clearMute = clearMuteFn
	}
	return func() { procOf, alive, kill, setMute, clearMute = p, a, k, s, c }
}

// Begin is begin: the claim to start a Tray, as runForeground takes it after its first look.
func Begin(dirs platform.Dirs) (release func(), ok bool) { return begin(dirs) }

// SetRunKey points the Windows autostart entry at another registry key for one test.
func SetRunKey(key string) func() {
	old := runKey
	runKey = key
	return func() { runKey = old }
}

// RunDoctor is runDoctor with the machine's calls given.
func RunDoctor(env cli.Env, goos, exe string, start func([]string) error, lookPath func(string) (string, error), report func(string) ([]byte, error)) error {
	return runDoctor(env, goos, exe, doctorOS{start: start, lookPath: lookPath, report: report})
}

// RunUpdate is runUpdate with the machine's calls given.
func RunUpdate(env cli.Env, goos, exe string, start func([]string) error, lookPath func(string) (string, error)) error {
	return runUpdate(env, goos, exe, doctorOS{start: start, lookPath: lookPath})
}

// SetAskEvery sets how often a Tray asks for a newer release, for one test.
func SetAskEvery(d time.Duration) func() {
	old := askEvery
	askEvery = d
	return func() { askEvery = old }
}

// SetClickWait sets how long go -Embedding waits for its click, for one test.
func SetClickWait(d time.Duration) func() {
	old := clickWait
	clickWait = d
	return func() { clickWait = old }
}

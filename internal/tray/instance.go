// SPDX-License-Identifier: MIT

package tray

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/astro05/AgentBell/internal/platform"
)

// The files of a running Tray (§3.3), and the times of D2 and D3.
const (
	trayDir     = "tray"
	trayFile    = "tray.json"
	stopFile    = "stop"
	heartbeat   = 2 * time.Second // how often tray.json is rewritten
	staleAfter  = 5 * time.Second // a heartbeat older than this: no Tray runs
	stopWait    = 3 * time.Second // how long --stop waits before it kills
	startWait   = 3 * time.Second // how long `tray` waits for the new Tray's heartbeat
	timeLayout  = "2006-01-02T15:04:05.000Z07:00"
	trayVersion = 1
)

// The codes of the Tray (§4.2).
const (
	CodeUnavailable    = "E_TRAY_UNAVAILABLE"
	CodeStop           = "E_TRAY_STOP"
	CodeAutostartWrite = "E_AUTOSTART_WRITE"
	CodeNotFound       = "E_SESSION_NOT_FOUND"
	CodeGoNone         = "E_GO_NONE"
	CodeNoClick        = "E_NO_CLICK"
)

// instanceFile is tray.json.
type instanceFile struct {
	SchemaVersion int    `json:"schemaVersion"`
	PID           int    `json:"pid"`
	Start         string `json:"start"`
	Heartbeat     string `json:"heartbeat"`
	Version       string `json:"version"`
}

// instance is a Tray as tray.json describes it.
type instance struct {
	proc      platform.Proc
	heartbeat time.Time
	version   string
}

// Seams for tests: the process table.
var (
	procOf = platform.ProcOf
	alive  = platform.Alive
	now    = time.Now
	kill   = func(pid int) error {
		p, err := os.FindProcess(pid)
		if err != nil {
			return err
		}
		return p.Kill()
	}
)

func dirOf(dirs platform.Dirs) string { return filepath.Join(dirs.State, trayDir) }

// readInstance reads tray.json; false when there is none, or it can't be read.
func readInstance(dirs platform.Dirs) (instance, bool) {
	b, err := os.ReadFile(filepath.Join(dirOf(dirs), trayFile))
	if err != nil {
		return instance{}, false
	}
	var f instanceFile
	if json.Unmarshal(b, &f) != nil || f.SchemaVersion != trayVersion || f.PID <= 0 {
		return instance{}, false
	}
	start, err1 := time.Parse(time.RFC3339Nano, f.Start)
	beat, err2 := time.Parse(time.RFC3339Nano, f.Heartbeat)
	if err1 != nil || err2 != nil {
		return instance{}, false
	}
	return instance{proc: platform.Proc{PID: f.PID, Start: start.UTC()}, heartbeat: beat, version: f.Version}, true
}

// live reports whether the Tray i describes runs: its heartbeat is fresh, and its pid is alive
// with that start time (D2, EC-03).
func (i instance) live() bool {
	age := now().Sub(i.heartbeat)
	return age < staleAfter && age > -staleAfter && alive(i.proc)
}

// Running reports whether a Tray is running for this user (D2).
func Running(dirs platform.Dirs) bool {
	if dirs.State == "" {
		return false
	}
	i, ok := readInstance(dirs)
	return ok && i.live()
}

// writeInstance writes tray.json for this process.
func writeInstance(dirs platform.Dirs, self platform.Proc, version string) error {
	dir := dirOf(dirs)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(instanceFile{
		SchemaVersion: trayVersion,
		PID:           self.PID,
		Start:         self.Start.UTC().Format(timeLayout),
		Heartbeat:     now().UTC().Format(timeLayout),
		Version:       version,
	})
	tmp := filepath.Join(dir, trayFile+".tmp-"+strconv.Itoa(os.Getpid()))
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	var err error
	for range 3 { // Windows refuses a rename while a reader has the file open
		if err = os.Rename(tmp, filepath.Join(dir, trayFile)); err == nil {
			return nil
		}
		time.Sleep(15 * time.Millisecond)
	}
	_ = os.Remove(tmp)
	return err
}

// removeInstance removes tray.json and stop, when tray.json is this process's.
func removeInstance(dirs platform.Dirs, self platform.Proc) {
	if i, ok := readInstance(dirs); !ok || i.proc.PID == self.PID {
		_ = os.Remove(filepath.Join(dirOf(dirs), trayFile))
	}
	_ = os.Remove(filepath.Join(dirOf(dirs), stopFile))
}

// stopAsked reports whether `tray --stop` wrote the stop file.
func stopAsked(dirs platform.Dirs) bool {
	_, err := os.Stat(filepath.Join(dirOf(dirs), stopFile))
	return err == nil
}

// errNotRunning is Stop's answer when there was no Tray to stop.
var errNotRunning = errors.New("the AgentBell tray isn't running")

// Stop ends a running Tray (D3); nil when none runs.
func Stop(ctx context.Context, dirs platform.Dirs) error {
	err := stop(ctx, dirs)
	if errors.Is(err, errNotRunning) {
		return nil
	}
	return err
}

// stop is Stop that tells "none was running" apart, for `tray --stop`'s text.
func stop(ctx context.Context, dirs platform.Dirs) error {
	if dirs.State == "" {
		return errNotRunning
	}
	i, ok := readInstance(dirs)
	if !ok || !i.live() {
		return errNotRunning
	}
	if err := os.WriteFile(filepath.Join(dirOf(dirs), stopFile), nil, 0o600); err != nil && !errors.Is(err, fs.ErrExist) {
		return &StopError{PID: i.proc.PID, Err: err}
	}
	deadline := time.NewTimer(stopWait)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
			if !alive(i.proc) {
				removeInstance(dirs, i.proc)
				return nil
			}
			continue
		case <-deadline.C:
		}
		break
	}
	// It didn't stop by itself: killed, its start time checked first (EC-03).
	if p, err := procOf(i.proc.PID); err != nil || !p.Start.Equal(i.proc.Start) {
		removeInstance(dirs, i.proc)
		return nil
	}
	_ = kill(i.proc.PID)
	for range 20 {
		if !alive(i.proc) {
			removeInstance(dirs, i.proc)
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return &StopError{PID: i.proc.PID, Err: errors.New("it is still running")}
}

// StopError is a Tray that neither stopped nor could be killed (E_TRAY_STOP).
type StopError struct {
	PID int
	Err error
}

func (e *StopError) Error() string {
	return fmt.Sprintf("the AgentBell tray (pid %d) didn't stop: %v", e.PID, e.Err)
}

func (e *StopError) Unwrap() error { return e.Err }

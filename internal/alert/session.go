// SPDX-License-Identifier: MIT

package alert

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
)

// Session is one Session's last Event and what Go to needs: the file of SPEC-Alert-001 §3.3,
// schemaVersion 1 (D19).
type Session struct {
	Key       string    // the Session key (D20): 16 lower-case hex
	Agent     string    // AgentID
	AgentName string    // display name
	Event     Event     // the Session state: running, waiting, done or error
	Since     time.Time // when the Session entered this state (kept while the same Event repeats)
	Updated   time.Time // the time of its last Event
	Project   string    // as Origin step 2; "" for none
	Place     string    // as Origin step 3; "" for none
	Terminal  string    // one of Terminal apps; "" for none
	App       string    // one of Apps (D28); "" for none, and whenever Terminal is set
	Folder    string    // the cleaned absolute working folder (Origin step 1); "" for none
	Focus     FocusTarget
}

// FocusTarget is what Go to looks for (D21).
type FocusTarget struct {
	Agent platform.Proc     // the Agent process; zero when not found
	Chain []platform.Proc   // notify's ancestors, parent first, at most 8
	TTY   string            // the Agent process's terminal device, e.g. "/dev/ttys003"; "" on Windows or when none
	IDs   map[string]string // the Focus variables that are set; a value over 200 bytes or not printable ASCII is left out
}

// The rules of the Session state (SPEC-Alert-001 §3.1 "Session state").
const (
	sessionsDir    = "sessions"
	chainMax       = 8
	lateRunning    = 300 * time.Millisecond // D22
	focusValueMax  = 200
	sessionVersion = 1
	timeLayout     = "2006-01-02T15:04:05.000Z07:00" // RFC 3339 with milliseconds
)

// focusVariables are the Focus variables, in the spec's order.
var focusVariables = []string{
	"TMUX_PANE", "WEZTERM_PANE", "KITTY_WINDOW_ID", "ITERM_SESSION_ID", "TERM_SESSION_ID",
	"KONSOLE_DBUS_SERVICE", "KONSOLE_DBUS_SESSION", "WT_SESSION", "WINDOWID",
}

// shells are the executables that stand between an Agent and its Hook (D21): never the Agent.
var shells = map[string]bool{
	"sh": true, "bash": true, "dash": true, "zsh": true, "fish": true, "ksh": true, "tcsh": true,
	"csh": true, "nu": true, "cmd": true, "powershell": true, "pwsh": true, "env": true,
}

// isShell reports whether exe is one of the Shells: by name, case-insensitive, ".exe" ignored.
func isShell(exe string) bool {
	name := strings.ToLower(exe)
	return shells[strings.TrimSuffix(name, ".exe")]
}

// sessionKey is the Session key (D20): the Cooldown key when the Agent names a session, else a
// key of the Agent and the place, so one Agent's calls in one project are one Session.
func sessionKey(agent, session, place string) string {
	if session != "" {
		return cooldownKey(agent, session)
	}
	sum := sha256.Sum256([]byte(agent + "\x00place:" + place))
	return hex.EncodeToString(sum[:])[:16]
}

// recordSession writes r's Session state (D19). It fails open and logs nothing: the Alert goes
// ahead whatever happens here (INV-11). A Request without an Agent has no Session (EC-43). key is
// the Session's key when its file is there, for a clickable notification; "" otherwise.
func (a *Alerter) recordSession(env cli.Env, r Request, o origin, focus FocusTarget, now time.Time) (key string) {
	if r.Agent == "" || env.Dirs.State == "" {
		return ""
	}
	dir := filepath.Join(env.Dirs.State, sessionsDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	key = sessionKey(r.Agent, r.Session, o.place)
	s := Session{
		Key: key, Agent: r.Agent, AgentName: a.displayName(r.Agent), Event: r.Event,
		Since: now, Updated: now,
		Project: o.project, Place: o.place, Terminal: o.terminal, App: o.app, Folder: o.folder,
		Focus: focus,
	}
	if old, ok := readSessionFile(filepath.Join(dir, key+".json")); ok {
		if r.Event == EventRunning && old.Event != EventRunning && now.Sub(old.Updated) >= 0 && now.Sub(old.Updated) < lateRunning {
			return key // a before-tool hook that finished after the Event that followed it (D22)
		}
		if old.Event == r.Event {
			s.Since = old.Since
		}
	}
	if writeSessionFile(dir, s) != nil {
		return ""
	}
	clearOld(dir)
	return key
}

// focusTarget reads the Focus target of this process (D21): its ancestors, the Agent process
// (agent when the caller knows it, else the nearest ancestor that isn't a shell), the Agent
// process's terminal and the Focus variables.
func (a *Alerter) focusTarget(env cli.Env, agent *platform.Proc) FocusTarget {
	var f FocusTarget
	if chain, err := a.ancestors(os.Getpid(), chainMax); err == nil {
		f.Chain = chain
	}
	switch {
	case agent != nil:
		f.Agent = *agent
	default:
		for _, p := range f.Chain {
			if !isShell(p.Exe) {
				f.Agent = p
				break
			}
		}
	}
	if f.Agent.PID != 0 && runtime.GOOS != "windows" {
		f.TTY = platform.TTYOf(f.Agent.PID)
	}
	f.IDs = map[string]string{}
	for _, name := range focusVariables {
		if v := env.Getenv(name); v != "" && len(v) <= focusValueMax && printableASCII(v) {
			f.IDs[name] = v
		}
	}
	return f
}

func printableASCII(s string) bool {
	for _, c := range []byte(s) {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}

// sessionFile is the file of §3.3.
type sessionFile struct {
	SchemaVersion int       `json:"schemaVersion"`
	Key           string    `json:"key"`
	Agent         string    `json:"agent"`
	AgentName     string    `json:"agentName"`
	Event         Event     `json:"event"`
	Since         string    `json:"since"`
	Updated       string    `json:"updated"`
	Project       string    `json:"project"`
	Place         string    `json:"place"`
	Terminal      string    `json:"terminal"`
	App           string    `json:"app,omitempty"`
	Folder        string    `json:"folder"`
	Focus         focusFile `json:"focus"`
}

type focusFile struct {
	Agent *procFile         `json:"agent,omitempty"`
	Chain []procFile        `json:"chain,omitempty"`
	TTY   string            `json:"tty"`
	IDs   map[string]string `json:"ids"`
}

type procFile struct {
	PID   int    `json:"pid"`
	Start string `json:"start"`
	Exe   string `json:"exe"`
}

func toProcFile(p platform.Proc) procFile {
	return procFile{PID: p.PID, Start: formatTime(p.Start), Exe: p.Exe}
}

func (p procFile) proc() platform.Proc {
	return platform.Proc{PID: p.PID, Start: parseTime(p.Start), Exe: p.Exe}
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(timeLayout)
}

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// writeSessionFile writes s whole: a temp file of this process, renamed into place (three tries
// in 50 ms on Windows, where a reader may hold the old file for a moment).
func writeSessionFile(dir string, s Session) error {
	f := sessionFile{
		SchemaVersion: sessionVersion, Key: s.Key, Agent: s.Agent, AgentName: s.AgentName, Event: s.Event,
		Since: formatTime(s.Since), Updated: formatTime(s.Updated),
		Project: s.Project, Place: s.Place, Terminal: s.Terminal, App: s.App, Folder: s.Folder,
		Focus: focusFile{TTY: s.Focus.TTY, IDs: s.Focus.IDs},
	}
	if f.Focus.IDs == nil {
		f.Focus.IDs = map[string]string{}
	}
	if s.Focus.Agent.PID != 0 {
		agent := toProcFile(s.Focus.Agent)
		f.Focus.Agent = &agent
	}
	for _, p := range s.Focus.Chain {
		f.Focus.Chain = append(f.Focus.Chain, toProcFile(p))
	}
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	return writeWhole(filepath.Join(dir, s.Key+".json"), b)
}

// writeWhole writes b to path through a temp file and a rename.
func writeWhole(path string, b []byte) error {
	tmp := path + ".tmp-" + strconv.Itoa(os.Getpid())
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	var err error
	for range 3 {
		if err = os.Rename(tmp, path); err == nil {
			return nil
		}
		time.Sleep(17 * time.Millisecond)
	}
	_ = os.Remove(tmp)
	return err
}

// readSessionFile reads one Session file; false when it can't be read, doesn't parse, or isn't
// of schemaVersion 1.
func readSessionFile(path string) (Session, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Session{}, false
	}
	var f sessionFile
	if json.Unmarshal(b, &f) != nil || f.SchemaVersion != sessionVersion || !isKey(f.Key) {
		return Session{}, false
	}
	s := Session{
		Key: f.Key, Agent: f.Agent, AgentName: f.AgentName, Event: f.Event,
		Since: parseTime(f.Since), Updated: parseTime(f.Updated),
		Project: f.Project, Place: f.Place, Terminal: f.Terminal, Folder: f.Folder,
		Focus: FocusTarget{TTY: f.Focus.TTY, IDs: f.Focus.IDs},
	}
	if IsApp(f.App) && f.Terminal == "" {
		s.App = f.App // any other text isn't an app's name
	}
	if f.Focus.Agent != nil {
		s.Focus.Agent = f.Focus.Agent.proc()
	}
	for _, p := range f.Focus.Chain {
		s.Focus.Chain = append(s.Focus.Chain, p.proc())
	}
	return s, true
}

// isKey reports whether key is a Session key: 16 lower-case hex.
func isKey(key string) bool {
	if len(key) != 16 {
		return false
	}
	for _, c := range []byte(key) {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// IsSessionKey reports whether key is a Session key: 16 lower-case hex (what `go` and _alert's
// --session accept).
func IsSessionKey(key string) bool { return isKey(key) }

// ReadSessions returns every Session file it can read and parse with schemaVersion 1; others
// are skipped.
func ReadSessions(dirs platform.Dirs) []Session {
	if dirs.State == "" {
		return nil
	}
	dir := filepath.Join(dirs.State, sessionsDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var sessions []Session
	for _, e := range entries {
		name := e.Name()
		key, ok := strings.CutSuffix(name, ".json")
		if !ok || !isKey(key) || e.IsDir() {
			continue
		}
		if s, ok := readSessionFile(filepath.Join(dir, name)); ok && s.Key == key {
			sessions = append(sessions, s)
		}
	}
	return sessions
}

// ReadSession reads the Session called key.
func ReadSession(dirs platform.Dirs, key string) (Session, bool) {
	if dirs.State == "" || !isKey(key) {
		return Session{}, false
	}
	s, ok := readSessionFile(filepath.Join(dirs.State, sessionsDir, key+".json"))
	return s, ok && s.Key == key
}

// RemoveSession deletes one Session file; nil when it is already gone.
func RemoveSession(dirs platform.Dirs, key string) error {
	if dirs.State == "" || !isKey(key) {
		return nil
	}
	err := os.Remove(filepath.Join(dirs.State, sessionsDir, key+".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

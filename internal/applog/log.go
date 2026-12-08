// SPDX-License-Identifier: MIT

// Package applog is AgentBell's log file: one logfmt line per record, typed fields only, capped
// in size (SPEC-001 §3.1 "Log record", D5).
package applog

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Level is how serious a Record is.
type Level int

// The levels, written as "info", "warn" and "error".
const (
	Info Level = iota
	Warn
	Error
)

func (l Level) String() string {
	switch l {
	case Warn:
		return "warn"
	case Error:
		return "error"
	default:
		return "info"
	}
}

// Record is one log line. It has no free-text field for an Agent's data: what an Agent sends
// can't reach the log (SPEC-001 INV-03).
type Record struct {
	Level      Level
	Cmd        string // command name
	Agent      string // AgentID or ""
	Event      string // "done" | "waiting" | "error" | ""
	Outcome    string // a constant from the calling module, e.g. "handed-off"
	Code       string // E_… or ""
	DurationMs int64
}

const (
	fileName = "agentbell.log"

	maxFile  = 256 << 10 // bytes; a file may pass it by one record
	maxValue = 200       // bytes of one value

	codeInternal = "E_INTERNAL"
	maxInternal  = 4 << 10 // bytes of the outcome of an E_INTERNAL record
)

// Logger appends Records to agentbell.log in the state folder.
type Logger struct {
	path    string    // "" when there is no state folder
	problem string    // why records can't be written; "" while nothing is known against it
	opened  bool      // the log file has been opened for writing, or found unwritable
	echo    io.Writer // also gets every record; nil: none
}

// Open returns the Logger of the state folder. It never fails and never returns nil: if the
// folder is unknown or can't be made or written, Write does nothing and Problem says why. It
// touches nothing on disk: the folder is made when the first record is written, so a command
// that logs nothing (help, version) leaves nothing behind.
func Open(stateDir string) *Logger {
	if stateDir == "" { // SPEC-001 EC-21
		return &Logger{problem: "the state folder is unknown"}
	}
	return &Logger{path: filepath.Join(stateDir, fileName)}
}

// Path is the log file's path, also when the file can't be written; "" without a state folder.
func (l *Logger) Path() string { return l.path }

// Problem is "" when logging works, else a short reason for doctor's Log section.
func (l *Logger) Problem() string {
	if l.problem == "" && !l.opened {
		// No record was written yet: see whether one could be.
		if f, err := l.open(); err == nil {
			_ = f.Close()
		}
	}
	return l.problem
}

// open opens the log file for appending, making the state folder if need be, and keeps the
// reason when that fails.
func (l *Logger) open() (*os.File, error) {
	l.opened = true
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		l.problem = "the state folder can't be made: " + err.Error()
		return nil, err
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		l.problem = "the log file can't be written: " + err.Error()
	}
	return f, err
}

// EchoTo makes the Logger also write every record to w, in the same form (--verbose).
func (l *Logger) EchoTo(w io.Writer) { l.echo = w }

// Write appends r as one line, with the time. It never returns an error and never panics: a
// record that can't be written is dropped (INV-05).
func (l *Logger) Write(r Record) {
	text := line(time.Now(), r)
	if l.echo != nil {
		_, _ = io.WriteString(l.echo, text)
	}
	if l.problem != "" {
		return
	}
	// A record that would take the file past the cap starts a new file; the full one becomes
	// agentbell.log.1, replacing any older one (D5). If the rename fails, the record is appended
	// anyway and the next write tries again.
	if info, err := os.Stat(l.path); err == nil && info.Size()+int64(len(text)) > maxFile {
		_ = os.Rename(l.path, l.path+".1")
	}
	f, err := l.open()
	if err != nil {
		return
	}
	// One write per record, on a file opened for appending: lines of several processes don't mix.
	_, _ = f.WriteString(text)
	_ = f.Close()
}

// line is r as it stands in the file.
func line(now time.Time, r Record) string {
	var b strings.Builder
	b.WriteString("time=" + now.UTC().Format("2006-01-02T15:04:05.000Z"))
	b.WriteString(" level=" + r.Level.String())
	b.WriteString(" cmd=" + value(r.Cmd, maxValue))
	b.WriteString(" agent=" + value(r.Agent, maxValue))
	b.WriteString(" event=" + value(r.Event, maxValue))
	outcome := maxValue
	if r.Code == codeInternal { // the stack trace of a panic, or the text of an untyped error
		outcome = maxInternal
	}
	b.WriteString(" outcome=" + value(r.Outcome, outcome))
	b.WriteString(" code=" + value(r.Code, maxValue))
	b.WriteString(" duration_ms=" + strconv.FormatInt(r.DurationMs, 10))
	b.WriteByte('\n')
	return b.String()
}

// value is s as a logfmt value: cut to limit bytes at a whole character, and quoted, with
// newlines and other control characters escaped, when it isn't one plain word.
func value(s string, limit int) string {
	if len(s) > limit {
		for limit > 0 && !utf8.RuneStart(s[limit]) { // don't cut inside a character
			limit--
		}
		s = s[:limit]
	}
	plain := func(r rune) bool { return r != ' ' && r != '"' && r != '=' && r != '\\' && unicode.IsPrint(r) }
	if strings.IndexFunc(s, func(r rune) bool { return !plain(r) }) < 0 {
		return s
	}
	return strconv.Quote(s)
}

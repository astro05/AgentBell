// SPDX-License-Identifier: MIT

// Package edit changes the files of Agents safely (SPEC-Setup-001 §3.1 "Editing", §3.3): it
// reads a file or refuses it, adds and removes AgentBell's own entries without touching another
// byte, keeps one backup, and writes through a temporary file that is renamed into place.
package edit

import (
	"errors"
	"io/fs"
)

// Format is how a file is read, changed and checked.
type Format string

// The formats of the files AgentBell changes.
const (
	FormatJSON   Format = "json"   // strict JSON: no comments, no trailing commas
	FormatJSONC  Format = "jsonc"  // JSON with comments and trailing commas
	FormatTOML   Format = "toml"   // changed by an AgentBell block
	FormatYAML   Format = "yaml"   // changed by an AgentBell block
	FormatScript Format = "script" // a shell script, changed by an AgentBell block
	FormatOwn    Format = "own"    // a file that is AgentBell's as a whole (agentbell.*)
)

// Change is one file as it is and as it shall be. Integrations describe changes; only Apply
// writes them (SPEC-Setup-001 D1).
type Change struct {
	Path    string
	Format  Format
	Before  []byte      // the bytes read; nil: the file doesn't exist
	After   []byte      // nil: delete the file
	Mode    fs.FileMode // for a new file: 0644, scripts 0755; an existing file keeps its mode
	Summary []string    // one line per Hook added, updated or removed; never file content
	// NoBackup is set by Setup, never by an Integration: Before already holds entries of
	// AgentBell's, so it is not the file as it was before AgentBell, and no backup is made of it.
	NoBackup bool
}

// The codes of this package's errors (SPEC-Setup-001 §4.2).
const (
	CodeParse       = "E_PARSE"
	CodeConflict    = "E_CONFLICT"
	CodeFileChanged = "E_FILE_CHANGED"
	CodeFileWrite   = "E_FILE_WRITE"
)

// Error is why a file can't be read, changed or written. Its Message never quotes the file.
type Error struct {
	Code    string
	Message string
	Path    string // the file it is about; "" where the caller knows it (see At)
}

func (e *Error) Error() string { return e.Message + " (" + e.Code + ")" }

// At names the file an error of this package is about, for the message the user gets. Another
// error, or none, comes back as it is.
func At(path string, err error) error {
	var coded *Error
	if !errors.As(err, &coded) {
		return err
	}
	return &Error{Code: coded.Code, Message: coded.Message, Path: path}
}

// BackupSuffix ends the name of the one backup AgentBell keeps of a file (SPEC-Setup-001 D5).
const BackupSuffix = ".agentbell.bak"

// MaxFileSize is the size above which AgentBell refuses an Agent's file (SPEC-Setup-001 A3).
const MaxFileSize = 8 << 20

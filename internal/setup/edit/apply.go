// SPDX-License-Identifier: MIT

package edit

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/tailscale/hujson"
)

// ApplyOptions says how Apply goes about its changes.
type ApplyOptions struct {
	DryRun bool // check and report, and write nothing
}

// Result is what became of one Change.
type Result struct {
	Path   string
	Backup string // the backup's path when one was written now or is there already; "" otherwise
	Err    error  // an *Error: E_FILE_CHANGED, E_FILE_WRITE, E_CONFLICT
}

// How often a rename is tried while another program holds the file open, which only Windows
// refuses, and how long Apply waits in between (SPEC-Setup-001 A2).
const (
	renameTries = 3
	renameWait  = 50 * time.Millisecond
)

// rename is os.Rename; a test puts a failing one in its place.
var rename = os.Rename

// pause waits between two tries of a rename; a test puts its own in its place.
var pause = func() { time.Sleep(renameWait) }

// Apply writes changes, one file each, by the rules of SPEC-Setup-001 §3.3, and returns one
// result per change, in order. A change that fails leaves its file as it was; the others go on.
//
// A backup whose file has become what the backup holds is of no use any more: Apply deletes it.
// That is what happens when the last of AgentBell's entries is taken out again (D5).
func Apply(changes []Change, opts ApplyOptions) []Result {
	results := make([]Result, len(changes))
	for i, c := range changes {
		results[i] = apply(c, opts)
	}
	return results
}

func apply(c Change, opts ApplyOptions) Result {
	r := Result{Path: c.Path}
	backup := c.Path + BackupSuffix
	// A link is followed: its target is what changes, and the link stays (EC-16).
	target := follow(c.Path)

	// 1. The file must still be what the change was planned on.
	now, err := os.ReadFile(target)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		now = nil
	case err != nil:
		r.Err = &Error{Code: CodeFileChanged, Message: "the file can't be read any more: " + reason(err)}
		return r
	case now == nil:
		now = []byte{} // an empty file is there
	}
	if (now == nil) != (c.Before == nil) || !bytes.Equal(now, c.Before) {
		r.Err = &Error{Code: CodeFileChanged, Message: "the file changed while AgentBell was working; run the command again"}
		return r
	}
	if err := check(c); err != nil {
		r.Err = err
		return r
	}

	info, statErr := os.Stat(backup)
	hasBackup := statErr == nil && !info.IsDir()
	needsBackup := now != nil && !hasBackup && c.Format != FormatOwn && !c.NoBackup
	if hasBackup || needsBackup {
		r.Backup = backup
	}
	if opts.DryRun {
		return r
	}

	mode := c.Mode
	if mode == 0 {
		mode = 0o644 // a change that names no mode makes an ordinary file
	}
	if info, err := os.Stat(target); err == nil {
		mode = info.Mode().Perm()
	}
	// 2. The backup, once: the file's exact bytes and mode.
	if needsBackup {
		if err := writeFile(backup, now, mode); err != nil {
			r.Backup = ""
			r.Err = writeError("the backup can't be written", err)
			return r
		}
	}
	// 3 to 6. The new content, or no file.
	if c.After == nil {
		if err := os.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
			r.Err = writeError("the file can't be removed", err)
		}
		return r
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		r.Err = writeError("its folder can't be made", err)
		return r
	}
	if err := writeFile(target, c.After, mode); err != nil {
		r.Err = writeError("the file can't be written", err)
		return r
	}
	if r.Backup != "" {
		if old, err := os.ReadFile(backup); err == nil && bytes.Equal(old, c.After) && os.Remove(backup) == nil {
			r.Backup = ""
		}
	}
	return r
}

// The most links follow goes through by hand: more than that is a ring of links.
const maxLinks = 40

// follow returns the file that path leads to through links. A link whose target isn't there yet
// (a dotfiles manager makes such) still leads to that target: the file is made there, and the
// link is never replaced by a file (§4.4).
func follow(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	at := path
	for range maxLinks {
		to, err := os.Readlink(at)
		if err != nil {
			return at // no link: a file that isn't there yet, or the end of the chain
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(filepath.Dir(at), to)
		}
		at = to
	}
	return path
}

// check reads a change's new content as its format: what doesn't parse is never written.
func check(c Change) error {
	if c.After == nil {
		return nil
	}
	var err error
	text := bytes.TrimPrefix(c.After, byteOrderMark)
	blank := len(bytes.TrimSpace(text)) == 0 // a file that held nothing may hold nothing again
	switch c.Format {
	case FormatJSON:
		if !blank && !json.Valid(text) {
			err = errors.New("not JSON")
		}
	case FormatJSONC:
		if !blank {
			_, err = hujson.Parse(text)
		}
	case FormatTOML:
		err = CheckTOML(c.After)
	case FormatYAML:
		err = CheckYAML(c.After)
	case FormatScript, FormatOwn:
	}
	if err != nil {
		return &Error{Code: CodeConflict, Message: "the file couldn't be read any more with AgentBell's change in it; nothing was written"}
	}
	return nil
}

// writeFile puts content into path as a whole: into a temporary file next to it, which is then
// renamed over it. Whatever fails, path is left as it was and the temporary file is gone.
func writeFile(path string, content []byte, mode fs.FileMode) (err error) {
	tmp := path + ".agentbell-tmp-" + strconv.Itoa(os.Getpid())
	defer func() {
		if err != nil {
			_ = os.Remove(tmp)
		}
	}()
	// Made anew: a file left under that name by a run that was cut short, or a link, is taken
	// away and never written through.
	if left, statErr := os.Lstat(tmp); statErr == nil && !left.IsDir() {
		if err = os.Remove(tmp); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err = f.Write(content); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	// The mode asked for, whatever the umask made of it.
	if err = os.Chmod(tmp, mode); err != nil {
		return err
	}
	for try := 1; ; try++ {
		if err = rename(tmp, path); err == nil || runtime.GOOS != "windows" || try == renameTries {
			return err
		}
		pause()
	}
}

func writeError(what string, err error) *Error {
	return &Error{Code: CodeFileWrite, Message: what + ": " + reason(err)}
}

// reason is the operating system's own word for err, without the path.
func reason(err error) string {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err.Error()
	}
	var linkErr *os.LinkError
	if errors.As(err, &linkErr) {
		return linkErr.Err.Error()
	}
	return err.Error()
}

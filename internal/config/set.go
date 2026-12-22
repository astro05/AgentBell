// SPDX-License-Identifier: MIT

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/tailscale/hujson"
)

// Set checks value for key and writes it into the config file at path, changing nothing else in
// the file. A file or folder that doesn't exist yet is made. Its errors are *Error with CodeKey,
// CodeValue, CodeParse or CodeWrite.
func Set(path, key, value string) error {
	lit, err := literal(key, value)
	if err != nil {
		return err
	}
	return change(path, true, func(doc *document) (bool, error) { return doc.set(strings.Split(key, "."), lit) })
}

// Unset removes key from the config file at path, so that it has its default again. A key the
// file doesn't hold changes nothing. Its errors are *Error with CodeKey, CodeParse or CodeWrite.
func Unset(path, key string) error {
	// Keys() ends in the pattern of an Agent's key, which is not a key itself.
	if id, ok := agentOf(key); ok && !isAgentID(id) || !ok && !slices.Contains(Keys(), key) {
		return unknownKey(key)
	}
	return change(path, false, func(doc *document) (bool, error) { return doc.remove(strings.Split(key, ".")), nil })
}

// literal checks value, as typed on the command line, for key, and returns it as JSON.
func literal(key, value string) (hujson.Literal, error) {
	invalid := func(format string, args ...any) (hujson.Literal, error) {
		return nil, &Error{Code: CodeValue, Message: fmt.Sprintf(format, args...)}
	}
	switch key {
	case keySoundEnabled, keyDesktopOn, keyEventDone, keyEventWaiting, keyEventError, keyTrayCounts,
		keyPhoneOn, keyPhoneDone, keyPhoneWaiting, keyPhoneError, keyPhoneShowProject, keyUpdateCheck:
	case keyPhoneChannel:
		if !ValidChannel(value) {
			return invalid("%s must be %s", key, channelRule)
		}
		return hujson.String(value), nil
	case keyPhoneServer:
		server, ok := phoneServer(value)
		if !ok {
			return invalid("%s must be %s", key, serverRule)
		}
		return hujson.String(server), nil
	case keyCooldown:
		n, err := strconv.Atoi(value)
		if err != nil || n < minCooldown || n > maxCooldown {
			return invalid("%s must be a whole number from %d to %d", key, minCooldown, maxCooldown)
		}
		return hujson.Int(int64(n)), nil
	case keySoundDefault, keySoundDone, keySoundWaiting, keySoundError:
		ref := SoundRef(value)
		if !ref.valid() {
			return invalid("%s must be %s, or the full path of a .wav file", key, soundChoices())
		}
		if !ref.BuiltIn() {
			if info, err := os.Stat(value); err != nil || info.IsDir() {
				return invalid("%s: there is no file %s; it must be %s, or the full path of a .wav file", key, value, soundChoices())
			}
		}
		return hujson.String(value), nil
	default:
		id, ok := agentOf(key)
		if !ok {
			return nil, unknownKey(key)
		}
		if !isAgentID(id) {
			return invalid("an Agent ID has lower-case letters, digits and single hyphens, like claude-code")
		}
	}
	switch value {
	case "true", "false":
		return hujson.Bool(value == "true"), nil
	}
	return invalid("%s must be true or false", key)
}

// ErrNoFile is the error for a machine where the config file has no path (SPEC-001 EC-21).
var ErrNoFile = &Error{Code: CodeWrite, Message: "there is no folder for the config file: the home folder is unknown; set AGENTBELL_CONFIG to the file to use"}

// writing lets one Set or Unset of this process at a time read, change and write the file.
// Other processes are not held back: of two that write at the same moment, one may lose its
// change, but the file is whole after each (SPEC-001 NG4, EC-15).
var writing sync.Mutex

// change reads the config file at path, lets edit change it, and writes it back when edit says
// it changed something. With create, a file that is missing or empty starts as a new one.
func change(path string, create bool, edit func(*document) (changed bool, err error)) error {
	if path == "" {
		return ErrNoFile
	}
	writing.Lock()
	defer writing.Unlock()

	// A config file that is a link (to a file kept with the user's other dotfiles) stays one:
	// what it points to is read and replaced. Messages name the path the user knows.
	target := path
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		target = resolved
	} else if dest, err := os.Readlink(path); err == nil { // a link to a file that isn't there yet
		if !filepath.IsAbs(dest) {
			dest = filepath.Join(filepath.Dir(path), dest)
		}
		target = dest
	}
	unreadable := func(why any) error {
		return &Error{Code: CodeParse, Message: fmt.Sprintf("config file %s can't be read: %v; fix or remove it", path, why)}
	}
	text, err := os.ReadFile(target)
	// A file where one of the folders should be: there is no config file, and writing one will
	// say why it can't be made.
	if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
		return unreadable(reason(err))
	}
	doc, err := parse(text)
	if err != nil {
		return unreadable(err)
	}
	if doc.root == nil {
		if !create {
			return nil
		}
		fresh, err := parse([]byte("{\n  \"" + keyVersion + "\": " + strconv.Itoa(version) + "\n}\n"))
		if err != nil {
			return err
		}
		fresh.bom = doc.bom
		doc = fresh
	}
	changed, err := edit(&doc)
	if err != nil || !changed {
		return err
	}
	out := doc.value.Pack()
	if _, err := parse(out); err != nil {
		// A mistake in this package: better to refuse than to leave a file that can't be read.
		return fmt.Errorf("config: the changed file would not be valid: %w", err)
	}
	if doc.bom {
		out = append(slices.Clone(byteOrderMark), out...)
	}
	if err := write(target, out); err != nil {
		return &Error{Code: CodeWrite, Message: fmt.Sprintf("config file %s can't be written: %s", path, reason(err))}
	}
	return nil
}

// write puts content in the file at path in one step: a reader sees the old file or the new
// one, never part of one. A failure leaves the old file as it was.
func write(path string, content []byte) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.tmp-%d", path, os.Getpid())
	defer func() {
		if err != nil {
			_ = os.Remove(tmp) // best effort: the write's own error is the one to report
		}
	}()
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	if err == nil {
		err = f.Sync() // on disk before it takes the old file's place: a power cut leaves one of the two
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return replace(tmp, path)
}

// How often, and how long apart, replace tries again on Windows.
const (
	replaceTries = 5
	replaceWait  = 10 * time.Millisecond
)

// replace moves tmp into path's place. Windows refuses while another process has the file open,
// as every `notify` has for a moment when it reads its settings: there, it tries a few times.
func replace(tmp, path string) error {
	err := os.Rename(tmp, path)
	for try := 1; err != nil && runtime.GOOS == "windows" && try < replaceTries; try++ {
		time.Sleep(replaceWait)
		err = os.Rename(tmp, path)
	}
	return err
}

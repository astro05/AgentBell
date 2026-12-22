// SPDX-License-Identifier: MIT

package update

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
)

// How often GitHub is asked for the latest release (SPEC-Distribution-001 D25).
const (
	checkEvery = 24 * time.Hour
	retryAfter = time.Hour // after a request that failed
)

// lastCheck is <state>/update/check.json; the field order is the contract (§3.3).
type lastCheck struct {
	SchemaVersion int       `json:"schemaVersion"`
	Checked       time.Time `json:"checked"`
	Latest        string    `json:"latest"` // the tag GitHub named; after a failure the last known one, or ""
	Failed        bool      `json:"failed"`
}

// Latest returns what the running Tray asks for its Update notice (SPEC-Distribution-001 D25):
// the tag of the latest release when it is newer than this program, "" otherwise. GitHub is
// asked at most once a day, an hour after a request that failed; in between the answer comes
// from check.json. A development build and a go install copy are never checked. A failure is
// not an error here: the last known tag still answers.
func Latest(d Deps) func(ctx context.Context, env cli.Env) string {
	return func(ctx context.Context, env cli.Env) string {
		current := env.Build.Version
		if parse(current).n[0] < 0 || env.Dirs.State == "" || d.method(env) != Standalone {
			return ""
		}
		now := time.Now()
		if env.Now != nil {
			now = env.Now()
		}
		path := filepath.Join(env.Dirs.State, "update", "check.json")
		last, known := readCheck(path, now)
		wait := checkEvery
		if last.Failed {
			wait = retryAfter
		}
		if !known || now.Sub(last.Checked) >= wait {
			base := strings.TrimRight(env.Getenv(baseVar), "/")
			if base == "" {
				base = defaultBase
			}
			asking, cancel := context.WithTimeout(ctx, connectWait)
			tag, err := newClient(d.Get, current).latest(asking, base)
			cancel()
			last = lastCheck{SchemaVersion: 1, Checked: now.UTC(), Latest: last.Latest, Failed: err != nil}
			if err == nil {
				last.Latest = tag
			}
			writeCheck(path, last)
		}
		if last.Latest == "" || compare(current, last.Latest) >= 0 {
			return ""
		}
		return last.Latest
	}
}

// method is how the running copy was installed.
func (d Deps) method(env cli.Env) Method {
	exeOf, homeOf, goos := d.Executable, d.Home, d.GOOS
	if exeOf == nil {
		exeOf = executable
	}
	if homeOf == nil {
		homeOf = os.UserHomeDir
	}
	if goos == "" {
		goos = runtime.GOOS
	}
	exe, err := exeOf()
	if err != nil {
		return Go // unknown: nothing update could replace
	}
	home, _ := homeOf()
	return DetectMethod(exe, goos, env.Getenv, home)
}

// readCheck reads check.json; a file that is missing, doesn't parse, is of another schema or
// was written in the future counts as none.
func readCheck(path string, now time.Time) (lastCheck, bool) {
	var c lastCheck
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &c) != nil || c.SchemaVersion != 1 || c.Checked.After(now) || !validTag(c.Latest) {
		return lastCheck{}, false
	}
	return c, true
}

// validTag reports whether tag is a release tag, or none.
func validTag(tag string) bool { return tag == "" || tagPattern.MatchString(tag) }

// writeCheck writes check.json through a temporary file; a failure only means GitHub is asked
// again next time.
func writeCheck(path string, c lastCheck) {
	b, err := json.Marshal(c)
	if err != nil || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) != nil {
		return
	}
	if os.Rename(tmp, path) != nil {
		_ = os.Remove(tmp)
	}
}

// SPDX-License-Identifier: MIT

package e2e

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// configVar names the variable that says where the config file is (SPEC-001 §3.1 "Folders").
const configVar = "AGENTBELL_CONFIG"

// listing is the `config list --json` document (SPEC-001 §3.2).
type listing struct {
	SchemaVersion int    `json:"schemaVersion"`
	File          string `json:"file"`
	Settings      []struct {
		Key    string `json:"key"`
		Value  any    `json:"value"`
		Source string `json:"source"`
		// Project is the folder of a Project Sound (0.15.0); no other setting has the field.
		Project *string `json:"project"`
	} `json:"settings"`
	Problems []struct {
		Key     string `json:"key"`
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"problems"`
}

// settings prints l's settings as "key=value (source)" lines, in order.
func (l listing) settings() string {
	var b strings.Builder
	for _, s := range l.Settings {
		value, _ := json.Marshal(s.Value)
		fmt.Fprintf(&b, "%s=%s (%s)\n", s.Key, value, s.Source)
	}
	return b.String()
}

// problems prints l's problems as "key code" pairs, in order.
func (l listing) problems() string {
	var out []string
	for _, p := range l.Problems {
		out = append(out, fmt.Sprintf("%q %s", p.Key, p.Code))
	}
	return strings.Join(out, "; ")
}

// list runs `config list --json` with environ and reads its document, which must be the whole
// of stdout and hold no field the spec doesn't name.
func list(t *testing.T, environ []string) listing {
	t.Helper()
	r := runIn(t, environ, agentbell, "config", "list", "--json")
	if r.code != 0 || r.stderr != "" {
		t.Fatalf("config list --json: exit %d, stderr %q; want exit 0 and no stderr", r.code, r.stderr)
	}
	var l listing
	dec := json.NewDecoder(strings.NewReader(r.stdout))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&l); err != nil || dec.More() {
		t.Fatalf("config list --json printed %q; want exactly one JSON document (%v)", r.stdout, err)
	}
	if l.SchemaVersion != 1 || l.Settings == nil || l.Problems == nil {
		t.Fatalf("config list --json printed %q; want schemaVersion 1, and settings and problems as arrays", r.stdout)
	}
	return l
}

// The settings of a machine with no config file (SPEC-001 §3.1, AC-13).
const defaultSettings = `sound.enabled=true (default)
sound.default="chime" (default)
sound.done="chime" (default)
sound.waiting="bell" (default)
sound.error="chime" (default)
desktopNotification.enabled=false (default)
events.done=true (default)
events.waiting=true (default)
events.error=true (default)
cooldownSeconds=3 (default)
tray.taskbarCounts=true (default)
phone.enabled=false (default)
phone.events.done=false (default)
phone.events.waiting=true (default)
phone.events.error=true (default)
phone.showProject=true (default)
phone.server="https://ntfy.sh" (default)
update.check=true (default)
`

// configIn returns an isolated environment whose config file is <home>/config.json, and that path.
func configIn(home string) (environ []string, file string) {
	file = filepath.Join(home, "config.json")
	return with(isolatedEnv(home), map[string]string{configVar: file}), file
}

// writeFile writes content to path, making its folder first.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// readFile returns the bytes of path; "" when there is no such file.
func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

func TestConfigList(t *testing.T) {
	t.Run("SPEC-001-AC-13 config list shows every default on a machine with no config file", func(t *testing.T) {
		home := t.TempDir()
		l := list(t, isolatedEnv(home))

		if got := l.settings(); got != defaultSettings {
			t.Errorf("settings:\n%s\nwant:\n%s", got, defaultSettings)
		}
		if len(l.Problems) != 0 {
			t.Errorf("problems %s; want none", l.problems())
		}
		// The file it would read is the one of this OS (SPEC-001 §3.1 "Folders").
		want := filepath.Join(home, ".config", "agentbell", "config.json")
		if runtime.GOOS == "windows" {
			want = filepath.Join(home, "AppData", "Roaming", "agentbell", "config.json")
		}
		if l.File != want {
			t.Errorf("file %q; want %q", l.File, want)
		}
		if _, err := os.Stat(want); !os.IsNotExist(err) {
			t.Errorf("config list made the config file (%v); want it to change nothing", err)
		}

		// The same, for a person: the table, then nothing more.
		r := runIn(t, isolatedEnv(home), agentbell, "config", "list")
		table := settingsTable(
			[3]string{"sound.enabled", "true", "default"}, [3]string{"sound.default", "chime", "default"},
			[3]string{"sound.done", "chime", "default"}, [3]string{"sound.waiting", "bell", "default"},
			[3]string{"sound.error", "chime", "default"},
			[3]string{"desktopNotification.enabled", "false", "default"}, [3]string{"events.done", "true", "default"},
			[3]string{"events.waiting", "true", "default"}, [3]string{"events.error", "true", "default"},
			[3]string{"cooldownSeconds", "3", "default"}, [3]string{"tray.taskbarCounts", "true", "default"},
			[3]string{"phone.enabled", "false", "default"}, [3]string{"phone.events.done", "false", "default"},
			[3]string{"phone.events.waiting", "true", "default"}, [3]string{"phone.events.error", "true", "default"},
			[3]string{"phone.showProject", "true", "default"}, [3]string{"phone.server", "https://ntfy.sh", "default"},
			[3]string{"update.check", "true", "default"},
		)
		if r.code != 0 || r.stderr != "" || r.stdout != table {
			t.Errorf("config list: exit %d, stderr %q, stdout:\n%s\nwant exit 0 and:\n%s", r.code, r.stderr, r.stdout, table)
		}
	})

	t.Run("SPEC-001-AC-53 config list is a table of each setting, its value and where it comes from, then the problems", func(t *testing.T) {
		environ, file := configIn(t.TempDir())
		writeFile(t, file, `{"sound": {"default": "bell"}, "cooldownSeconds": "soon"}`)
		jsonBefore := runIn(t, environ, agentbell, "config", "list", "--json")
		if jsonBefore.code != 0 || !strings.HasPrefix(jsonBefore.stdout, `{"schemaVersion":1,`) {
			t.Fatalf("config list --json: exit %d, stdout %q", jsonBefore.code, jsonBefore.stdout)
		}

		r := runIn(t, environ, agentbell, "config", "list")
		const want = `╭─────────────────────────────┬─────────────────┬─────────────╮
│ Setting                     │ Value           │ From        │
├─────────────────────────────┼─────────────────┼─────────────┤
│ sound.enabled               │ true            │ default     │
│ sound.default               │ bell            │ config file │
│ sound.done                  │ bell            │ default     │
│ sound.waiting               │ bell            │ default     │
│ sound.error                 │ bell            │ default     │
│ desktopNotification.enabled │ false           │ default     │
│ events.done                 │ true            │ default     │
│ events.waiting              │ true            │ default     │
│ events.error                │ true            │ default     │
│ cooldownSeconds             │ 3               │ default     │
│ tray.taskbarCounts          │ true            │ default     │
│ phone.enabled               │ false           │ default     │
│ phone.events.done           │ false           │ default     │
│ phone.events.waiting        │ true            │ default     │
│ phone.events.error          │ true            │ default     │
│ phone.showProject           │ true            │ default     │
│ phone.server                │ https://ntfy.sh │ default     │
│ update.check                │ true            │ default     │
╰─────────────────────────────┴─────────────────┴─────────────╯
✗ cooldownSeconds  must be a whole number from 0 to 60; using 3 (E_CONFIG_VALUE)
`
		if r.code != 0 || r.stderr != "" || r.stdout != want {
			t.Errorf("config list: exit %d, stderr %q, stdout:\n%s\nwant exit 0 and:\n%s", r.code, r.stderr, r.stdout, want)
		}

		// The rest of config prints what it printed before.
		l := list(t, environ)
		wantSettings := strings.NewReplacer(`sound.default="chime" (default)`, `sound.default="bell" (file)`,
			`sound.done="chime" (default)`, `sound.done="bell" (default)`, `sound.error="chime" (default)`, `sound.error="bell" (default)`).Replace(defaultSettings)
		if got := l.settings(); got != wantSettings || l.problems() != `"cooldownSeconds" E_CONFIG_VALUE` {
			t.Errorf("config list --json: settings\n%s\nproblems %s; want\n%s\nand cooldownSeconds E_CONFIG_VALUE", got, l.problems(), wantSettings)
		}
		for args, want := range map[string]string{"get sound.default": "\"bell\"\n", "get cooldownSeconds": "3\n", "path": file + "\n"} {
			if r := runIn(t, environ, agentbell, append([]string{"config"}, strings.Fields(args)...)...); r.code != 0 || r.stdout != want || r.stderr != "" {
				t.Errorf("config %s: exit %d, stdout %q, stderr %q; want %q", args, r.code, r.stdout, r.stderr, want)
			}
		}
	})
}

// settingsTable is `config list`'s table of rows (Setting, Value, From) without colour (SPEC-001
// §3.2, D14): each column as wide as its widest cell, a space each side.
func settingsTable(rows ...[3]string) string {
	all := append([][3]string{{"Setting", "Value", "From"}}, rows...)
	var widths [3]int
	for _, r := range all {
		for i, cell := range r {
			widths[i] = max(widths[i], utf8.RuneCountInString(cell))
		}
	}
	border := func(left, middle, right string) string {
		parts := make([]string, 3)
		for i, w := range widths {
			parts[i] = strings.Repeat("─", w+2)
		}
		return left + strings.Join(parts, middle) + right + "\n"
	}
	line := func(r [3]string) string {
		cells := make([]string, 3)
		for i, cell := range r {
			cells[i] = " " + cell + strings.Repeat(" ", widths[i]-utf8.RuneCountInString(cell)) + " "
		}
		return "│" + strings.Join(cells, "│") + "│\n"
	}
	var b strings.Builder
	b.WriteString(border("╭", "┬", "╮") + line(all[0]) + border("├", "┼", "┤"))
	for _, r := range rows {
		b.WriteString(line(r))
	}
	b.WriteString(border("╰", "┴", "╯"))
	return b.String()
}

func TestConfigBrokenFile(t *testing.T) {
	t.Run("SPEC-001-AC-16 a config file that isn't valid JSON gives the defaults and a problem, and is never rewritten", func(t *testing.T) {
		environ, file := configIn(t.TempDir())
		const broken = `{ "sound": `
		writeFile(t, file, broken)

		l := list(t, environ)
		if got := l.settings(); got != defaultSettings {
			t.Errorf("settings:\n%s\nwant the defaults:\n%s", got, defaultSettings)
		}
		if got := l.problems(); got != `"" E_CONFIG_PARSE` {
			t.Errorf("problems %s; want one E_CONFIG_PARSE for the whole file", got)
		}

		want := "agentbell: config file " + file + " can't be read: line 1, column 12; fix or remove it (E_CONFIG_PARSE)\n"
		for _, args := range [][]string{{"config", "set", "events.error", "false"}, {"config", "unset", "events.error"}} {
			r := runIn(t, environ, agentbell, args...)
			if r.code != 1 || r.stdout != "" || r.stderr != want {
				t.Errorf("%v: exit %d, stdout %q, stderr %q; want exit 1 and stderr %q", args, r.code, r.stdout, r.stderr, want)
			}
			if got := readFile(t, file); got != broken {
				t.Errorf("%v changed the file to %q; want it left as it was", args, got)
			}
		}
	})
}

func TestConfigSet(t *testing.T) {
	t.Run("SPEC-001-AC-19 config set changes the bytes of its key only", func(t *testing.T) {
		before, err := os.ReadFile(filepath.Join("testdata", "commented.jsonc"))
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join("testdata", "commented.events-error-false.jsonc"))
		if err != nil {
			t.Fatal(err)
		}
		environ, file := configIn(t.TempDir())
		writeFile(t, file, string(before))

		for _, attempt := range []string{"the first time", "a second time"} {
			r := runIn(t, environ, agentbell, "config", "set", "events.error", "false")
			if r.code != 0 || r.stdout != "" || r.stderr != "" {
				t.Fatalf("%s: exit %d, stdout %q, stderr %q; want exit 0 and no output", attempt, r.code, r.stdout, r.stderr)
			}
			if got := readFile(t, file); got != string(want) {
				t.Errorf("%s, the file is:\n%q\nwant:\n%q", attempt, got, want)
			}
		}
		// And the setting is what was set, with nothing else disturbed.
		l := list(t, environ)
		wantSettings := `sound.enabled=true (default)
sound.default="bell" (file)
sound.done="bell" (default)
sound.waiting="bell" (default)
sound.error="bell" (default)
desktopNotification.enabled=false (default)
events.done=true (file)
events.waiting=true (file)
events.error=false (file)
cooldownSeconds=5 (file)
tray.taskbarCounts=true (default)
phone.enabled=false (default)
phone.events.done=false (default)
phone.events.waiting=true (default)
phone.events.error=true (default)
phone.showProject=true (default)
phone.server="https://ntfy.sh" (default)
update.check=true (default)
agents.codex.muted=false (file)
`
		if got := l.settings(); got != wantSettings || len(l.Problems) != 0 {
			t.Errorf("settings:\n%s\nwant:\n%s\nproblems: %s (want none)", got, wantSettings, l.problems())
		}
	})

	t.Run("SPEC-001-AC-20 config set makes the config file, and its folders, when they don't exist", func(t *testing.T) {
		home := t.TempDir()
		file := filepath.Join(home, "a b", "ñ", "config.json")
		environ := with(isolatedEnv(home), map[string]string{configVar: file})

		r := runIn(t, environ, agentbell, "config", "path")
		if r.code != 0 || r.stdout != file+"\n" || r.stderr != "" {
			t.Errorf("config path: exit %d, stdout %q, stderr %q; want %q", r.code, r.stdout, r.stderr, file+"\n")
		}
		if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
			t.Errorf("config path made the folder (%v); want it to change nothing", err)
		}

		// No home folder and no variable that names a config folder: there is no path to print (EC-21).
		nowhere := with(isolatedEnv(home), map[string]string{"HOME": "", "USERPROFILE": "", "XDG_CONFIG_HOME": "", "APPDATA": "", "LOCALAPPDATA": ""})
		const noFolder = "agentbell: there is no folder for the config file: the home folder is unknown; set AGENTBELL_CONFIG to the file to use (E_CONFIG_WRITE)\n"
		for _, args := range [][]string{{"config", "path"}, {"config", "set", "cooldownSeconds", "5"}} {
			if r := runIn(t, nowhere, agentbell, args...); r.code != 1 || r.stdout != "" || r.stderr != noFolder {
				t.Errorf("%v without a home folder: exit %d, stdout %q, stderr %q; want exit 1 and stderr %q", args, r.code, r.stdout, r.stderr, noFolder)
			}
		}

		r = runIn(t, environ, agentbell, "config", "set", "cooldownSeconds", "5")
		if r.code != 0 || r.stdout != "" || r.stderr != "" {
			t.Fatalf("config set: exit %d, stdout %q, stderr %q; want exit 0 and no output", r.code, r.stdout, r.stderr)
		}
		var got map[string]any
		if err := json.Unmarshal([]byte(readFile(t, file)), &got); err != nil {
			t.Fatalf("the new file %q is not plain JSON: %v", readFile(t, file), err)
		}
		if len(got) != 2 || got["version"] != 1.0 || got["cooldownSeconds"] != 5.0 {
			t.Errorf("the new file holds %v; want exactly version 1 and cooldownSeconds 5", got)
		}
		if runtime.GOOS != "windows" {
			for path, want := range map[string]os.FileMode{file: 0o600, filepath.Dir(file): 0o700, filepath.Dir(filepath.Dir(file)): 0o700} {
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if got := info.Mode().Perm(); got != want {
					t.Errorf("%s has mode %o; want %o", path, got, want)
				}
			}
		}
		// Nothing is left behind next to it.
		entries, err := os.ReadDir(filepath.Dir(file))
		if err != nil || len(entries) != 1 {
			t.Errorf("the folder holds %v (%v); want config.json only", entries, err)
		}
	})
}

func TestConfigSetRefuses(t *testing.T) {
	t.Run("SPEC-001-AC-21 config set refuses a key or a value that isn't one, and leaves the file alone", func(t *testing.T) {
		home := t.TempDir()
		environ, file := configIn(home)
		const before = "{\n  // mine\n  \"cooldownSeconds\": 7\n}\n"
		writeFile(t, file, before)

		keys := "sound.enabled, sound.default, sound.done, sound.waiting, sound.error, desktopNotification.enabled, " +
			"events.done, events.waiting, events.error, cooldownSeconds, tray.taskbarCounts, " +
			"phone.enabled, phone.channel, phone.events.done, phone.events.waiting, phone.events.error, phone.showProject, phone.server, update.check, " +
			"agents.<agent-id>.muted"
		missing := filepath.Join(home, "missing.wav")
		for _, tc := range []struct {
			key, value, want string
		}{
			{"nosuch", "1", "agentbell: unknown key \"nosuch\" (E_CONFIG_KEY)\nThe keys are: " + keys + "\n"},
			{"cooldownSeconds", "61", "agentbell: cooldownSeconds must be a whole number from 0 to 60 (E_CONFIG_VALUE)\n"},
			{"sound.default", "mp3.mp3", "agentbell: sound.default must be chime, bell, ping, blip, trill, knock, wood, or the full path of a .wav file (E_CONFIG_VALUE)\n"},
			{"sound.default", missing, "agentbell: sound.default: there is no file " + missing + "; it must be chime, bell, ping, blip, trill, knock, wood, or the full path of a .wav file (E_CONFIG_VALUE)\n"},
			{"events.done", "maybe", "agentbell: events.done must be true or false (E_CONFIG_VALUE)\n"},
			// A negative number is a value, not a flag.
			{"cooldownSeconds", "-1", "agentbell: cooldownSeconds must be a whole number from 0 to 60 (E_CONFIG_VALUE)\n"},
		} {
			r := runIn(t, environ, agentbell, "config", "set", tc.key, tc.value)
			if r.code != 2 || r.stdout != "" || r.stderr != tc.want {
				t.Errorf("config set %s %s: exit %d, stdout %q, stderr %q; want exit 2 and stderr %q", tc.key, tc.value, r.code, r.stdout, r.stderr, tc.want)
			}
			if got := readFile(t, file); got != before {
				t.Errorf("config set %s %s changed the file to %q", tc.key, tc.value, got)
			}
		}

		// The same key rules hold for get and unset.
		for _, args := range [][]string{{"config", "get", "nosuch"}, {"config", "unset", "nosuch"}} {
			r := runIn(t, environ, agentbell, args...)
			if r.code != 2 || r.stdout != "" || !strings.HasPrefix(r.stderr, "agentbell: unknown key \"nosuch\" (E_CONFIG_KEY)\n") {
				t.Errorf("%v: exit %d, stdout %q, stderr %q; want exit 2 with E_CONFIG_KEY", args, r.code, r.stdout, r.stderr)
			}
		}
		// A command line that isn't one is a usage error, and changes nothing either.
		for _, args := range [][]string{
			{"config"}, {"config", "show"}, {"config", "get"}, {"config", "set", "cooldownSeconds"},
			{"config", "set", "cooldownSeconds", "5", "6"}, {"config", "path", "--json"}, {"config", "set", "cooldownSeconds", "5", "--json"},
		} {
			r := runIn(t, environ, agentbell, args...)
			if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "(E_USAGE)\n") {
				t.Errorf("%v: exit %d, stdout %q, stderr %q; want exit 2 with E_USAGE", args, r.code, r.stdout, r.stderr)
			}
		}
		if got := readFile(t, file); got != before {
			t.Errorf("the file is now %q; want it unchanged", got)
		}
	})
}

func TestConfigGetUnset(t *testing.T) {
	t.Run("SPEC-001-AC-22 config get prints the value in effect, and config unset brings the default back", func(t *testing.T) {
		environ, file := configIn(t.TempDir())
		writeFile(t, file, "{\n  \"sound\": { \"default\": \"bell\" } // low\n}\n")
		var afterUnset string
		for i, step := range []struct {
			args []string
			want string
		}{
			{[]string{"config", "get", "sound.default"}, "\"bell\"\n"},
			{[]string{"config", "unset", "sound.default"}, ""},
			{[]string{"config", "get", "sound.default"}, "\"chime\"\n"},
			{[]string{"config", "unset", "sound.default"}, ""},
		} {
			r := runIn(t, environ, agentbell, step.args...)
			if r.code != 0 || r.stdout != step.want || r.stderr != "" {
				t.Errorf("step %d, %v: exit %d, stdout %q, stderr %q; want exit 0 and stdout %q", i+1, step.args, r.code, r.stdout, r.stderr, step.want)
			}
			switch i {
			case 1:
				afterUnset = readFile(t, file)
				if want := "{\n  \"sound\": { } // low\n}\n"; afterUnset != want {
					t.Errorf("after unset the file is %q; want %q", afterUnset, want)
				}
			case 3:
				if got := readFile(t, file); got != afterUnset {
					t.Errorf("the second unset changed the file to %q", got)
				}
			}
		}

		// An Event without a Sound of its own plays the default Sound the file sets, else its Event
		// default Sound: waiting's is bell (REQ-Alert-002).
		for _, c := range []struct{ content, want string }{
			{`{"sound": {"default": "bell"}}`, `"bell"`},
			{`{"sound": {"default": "chime"}}`, `"chime"`},
			{"", `"bell"`}, // no file
		} {
			content, want := c.content, c.want
			if content == "" {
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
			} else {
				writeFile(t, file, content)
			}
			if r := runIn(t, environ, agentbell, "config", "get", "sound.waiting"); r.code != 0 || r.stdout != want+"\n" || r.stderr != "" {
				t.Errorf("config get sound.waiting with the file %q: exit %d, stdout %q, stderr %q; want %s", content, r.code, r.stdout, r.stderr, want)
			}
		}

		// Every kind of value prints as JSON; the Sound of an Event without one of its own is the
		// default Sound, and an Agent the file doesn't name is not muted.
		writeFile(t, file, `{"sound": {"default": "bell", "error": "chime"}, "cooldownSeconds": 0, "agents": {"codex": {"muted": true}}}`)
		for key, want := range map[string]string{
			"sound.enabled": "true", "sound.done": `"bell"`, "sound.error": `"chime"`, "cooldownSeconds": "0",
			"agents.codex.muted": "true", "agents.gemini-cli.muted": "false",
		} {
			r := runIn(t, environ, agentbell, "config", "get", key)
			if r.code != 0 || r.stdout != want+"\n" || r.stderr != "" {
				t.Errorf("config get %s: exit %d, stdout %q, stderr %q; want %s", key, r.code, r.stdout, r.stderr, want)
			}
		}
	})

	t.Run("SPEC-001-AC-23 a Sound file's path with spaces, accents and an emoji comes back exactly", func(t *testing.T) {
		home := filepath.Join(t.TempDir(), "José Núñez")
		sound := filepath.Join(home, "Música", "🔔 ding.wav")
		writeFile(t, sound, "RIFF")
		environ := isolatedEnv(home)

		r := runIn(t, environ, agentbell, "config", "set", "sound.done", sound)
		if r.code != 0 || r.stdout != "" || r.stderr != "" {
			t.Fatalf("config set: exit %d, stdout %q, stderr %q; want exit 0 and no output", r.code, r.stdout, r.stderr)
		}
		r = runIn(t, environ, agentbell, "config", "get", "sound.done")
		var got string
		if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || got != sound || r.code != 0 {
			t.Errorf("config get sound.done printed %q (exit %d, %v); want the JSON string of %q", r.stdout, r.code, err, sound)
		}
		if strings.Contains(r.stdout, `\u`) {
			t.Errorf("config get sound.done printed %q; want the path's own characters, not escapes", r.stdout)
		}
		r = runIn(t, environ, agentbell, "config", "list")
		if r.code != 0 || !strings.Contains(r.stdout, "│ "+sound+" │ config file │\n") {
			t.Errorf("config list printed %q; want a line with the path %q as it is", r.stdout, sound)
		}
		if l := list(t, environ); !strings.HasPrefix(l.File, home) || !strings.Contains(l.settings(), `sound.done=`) {
			t.Errorf("config list --json: file %q, settings:\n%s\nwant the file under %q and sound.done listed", l.File, l.settings(), home)
		}

		// A 4,000-character path is kept whole too (EC-14). No such file can exist, so it is
		// written into the file by hand, as a user might.
		long := filepath.Join(home, strings.Repeat("d", 4000)+".wav")
		quoted, _ := json.Marshal(long)
		_, file := configIn(home)
		writeFile(t, file, `{"sound": {"waiting": `+string(quoted)+`}}`)
		r = runIn(t, with(environ, map[string]string{configVar: file}), agentbell, "config", "get", "sound.waiting")
		if err := json.Unmarshal([]byte(r.stdout), &got); err != nil || got != long {
			t.Errorf("config get of a 4,000-character path printed %d bytes (%v); want the path exactly", len(r.stdout), err)
		}
	})
}

func TestConfigReadOnly(t *testing.T) {
	t.Run("SPEC-001-AC-24 config set in a folder that can't be written fails and leaves the old file", func(t *testing.T) {
		if runtime.GOOS != "windows" && os.Geteuid() == 0 {
			t.Skip("root can write to a read-only folder")
		}
		home := t.TempDir()
		dir := filepath.Join(home, "settings")
		environ := with(isolatedEnv(home), map[string]string{configVar: filepath.Join(dir, "config.json")})
		file := filepath.Join(dir, "config.json")
		const before = `{"events": {"done": true}}`
		writeFile(t, file, before)
		readOnly(t, dir)

		r := runIn(t, environ, agentbell, "config", "set", "events.done", "false")
		if r.code != 1 || r.stdout != "" || !strings.HasPrefix(r.stderr, "agentbell: config file "+file+" can't be written: ") || !strings.HasSuffix(r.stderr, " (E_CONFIG_WRITE)\n") {
			t.Errorf("config set: exit %d, stdout %q, stderr %q; want exit 1 and E_CONFIG_WRITE with the OS's reason", r.code, r.stdout, r.stderr)
		}
		if got := readFile(t, file); got != before {
			t.Errorf("the file is now %q; want it unchanged", got)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 {
			t.Errorf("the folder holds %v (%v); want config.json only, no temporary file", entries, err)
		}
	})
}

// runFrom runs agentbell with args in folder, with the environment environ.
func runFrom(t *testing.T, environ []string, folder string, args ...string) result {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), agentbell, args...)
	// PWD as a shell sets it: the folder as given, which filepath.Abs keeps. Without it, the
	// current folder is read with its links resolved (/private/var for /var on macOS), unlike
	// the folders the test gives with --project.
	cmd.Dir, cmd.Env = folder, append(slices.Clone(environ), "PWD="+folder)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("agentbell %s: %v", strings.Join(args, " "), err)
		}
		code = exit.ExitCode()
	}
	return result{stdout.String(), stderr.String(), code}
}

func TestConfigProjectSound(t *testing.T) {
	t.Run("SPEC-001-AC-59 config set, get and unset project.sound by folder, changing only that entry", func(t *testing.T) {
		home := t.TempDir()
		environ, file := configIn(home)
		tmp := t.TempDir()
		api := filepath.Join(tmp, "api")
		web := filepath.Join(api, "web")
		if err := os.MkdirAll(web, 0o700); err != nil {
			t.Fatal(err)
		}
		const before = "{\n  // my settings\n  \"version\": 1,\n  \"cooldownSeconds\": 5 // five\n}\n"
		writeFile(t, file, before)

		ok := func(r result, what string) {
			t.Helper()
			if r.code != 0 || r.stderr != "" {
				t.Fatalf("%s: exit %d, %q", what, r.code, r.stderr)
			}
		}
		ok(runIn(t, environ, agentbell, "config", "set", "project.sound", "bell", "--project", api), "set --project api")
		first := readFile(t, file)
		ok(runIn(t, environ, agentbell, "config", "set", "project.sound", "bell", "--project", api), "set again")
		if again := readFile(t, file); again != first {
			t.Errorf("setting the same Sound again changed the file:\n%s\n%s", first, again)
		}
		if !strings.HasPrefix(first, "{\n  // my settings\n  \"version\": 1,\n  \"cooldownSeconds\": 5, // five\n") {
			t.Errorf("the rest of the file changed:\n%s", first)
		}
		ok(runFrom(t, environ, web, "config", "set", "project.sound", "chime"), "set from web")

		var c struct {
			Projects []struct{ Folder, Sound string }
		}
		if err := json.Unmarshal([]byte(stripComments(readFile(t, file))), &c); err != nil {
			t.Fatalf("the file is no longer JSON: %v\n%s", err, readFile(t, file))
		}
		if len(c.Projects) != 2 || c.Projects[0].Folder != api || c.Projects[1].Folder != web || c.Projects[1].Sound != "chime" {
			t.Errorf("projects = %+v; want api bell, then web chime", c.Projects)
		}

		if r := runIn(t, environ, agentbell, "config", "get", "project.sound", "--project", filepath.Join(web, "x")); r.stdout != "\"chime\"\n" {
			t.Errorf("get --project web/x = %q, %q; want \"chime\"", r.stdout, r.stderr)
		}
		if r := runIn(t, environ, agentbell, "config", "get", "project.sound", "--project", tmp); r.stdout != "null\n" {
			t.Errorf("get --project tmp = %q, %q; want null", r.stdout, r.stderr)
		}
		saved := readFile(t, file)
		if r := runIn(t, environ, agentbell, "config", "set", "project.sound", "bell", "--project", filepath.Join(tmp, "gone")); r.code != 2 || !strings.Contains(r.stderr, "(E_CONFIG_VALUE)") {
			t.Errorf("set --project gone: exit %d, %q; want E_CONFIG_VALUE, exit 2", r.code, r.stderr)
		}
		if r := runFrom(t, environ, web, "config", "set", "sound.default", "bell", "--project", "."); r.code != 2 || !strings.Contains(r.stderr, "(E_USAGE)") {
			t.Errorf("set sound.default --project: exit %d, %q; want E_USAGE, exit 2", r.code, r.stderr)
		}
		if after := readFile(t, file); after != saved {
			t.Errorf("a refused set changed the file")
		}

		ok(runIn(t, environ, agentbell, "config", "unset", "project.sound", "--project", api), "unset api")
		unset := readFile(t, file)
		if strings.Contains(unset, `"bell"`) || !strings.Contains(unset, `"chime"`) || !strings.HasPrefix(unset, "{\n  // my settings\n") {
			t.Errorf("after unset api:\n%s", unset)
		}
		ok(runIn(t, environ, agentbell, "config", "unset", "project.sound", "--project", api), "unset api again")
		if again := readFile(t, file); again != unset {
			t.Errorf("a second unset changed the file")
		}
	})

	t.Run("SPEC-001-AC-61 config list shows one row per Project Sound, and only those have a project", func(t *testing.T) {
		home := t.TempDir()
		environ, file := configIn(home)
		api, web := filepath.Join(home, "api"), filepath.Join(home, "web")
		q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
		writeFile(t, file, `{"agents": {"codex": {"muted": true}}, "projects": [{"folder": `+q(api)+`, "sound": "bell"}, {"folder": `+q(web)+`, "sound": "chime"}]}`)

		l := list(t, environ)
		var rows []string
		for i, s := range l.Settings {
			switch {
			case s.Key == "project.sound" && s.Project != nil:
				rows = append(rows, fmt.Sprintf("%d %s %v %s", i, *s.Project, s.Value, s.Source))
			case s.Project != nil:
				t.Errorf("%s has a project field", s.Key)
			}
		}
		n := len(l.Settings)
		if want := []string{fmt.Sprintf("%d %s bell file", n-2, api), fmt.Sprintf("%d %s chime file", n-1, web)}; strings.Join(rows, "|") != strings.Join(want, "|") {
			t.Errorf("project rows %q; want %q, last after the Agents", rows, want)
		}
		r := runIn(t, environ, agentbell, "config", "list")
		for _, folder := range []string{api, web} {
			if !strings.Contains(r.stdout, "project.sound · "+folder) {
				t.Errorf("config list has no row for %s:\n%s", folder, r.stdout)
			}
		}
	})
}

// stripComments drops the // comments a config file may hold, for encoding/json.
func stripComments(text string) string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if at := strings.Index(line, "//"); at >= 0 && !strings.Contains(line[:at], `"`) || at >= 0 && strings.Count(line[:at], `"`)%2 == 0 {
			line = line[:at]
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// SPDX-License-Identifier: MIT

package config_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/astro05/AgentBell/internal/config"
)

// code is the code of a config error; "" for nil, and the error's text for any other error.
func code(err error) string {
	var e *config.Error
	switch {
	case err == nil:
		return ""
	case errors.As(err, &e):
		return e.Code
	}
	return err.Error()
}

// content returns the bytes of the file at path; "" when it doesn't exist.
func content(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// blockWrites makes every later write of the config file at path fail: a folder takes the name
// of the temporary file a write starts with (SPEC-001 §3.3). A Set or Unset that still returns
// no error has not tried to write.
func blockWrites(t *testing.T, path string) {
	t.Helper()
	if err := os.Mkdir(fmt.Sprintf("%s.tmp-%d", path, os.Getpid()), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestSet(t *testing.T) {
	t.Run("SPEC-001-AC-19 Set changes the bytes of its key only, whatever the file looks like", func(t *testing.T) {
		for _, tc := range []struct{ name, before, key, value, want string }{
			{"a value on a line of its own doesn't lend its line break to the new key",
				"{\n  \"cooldownSeconds\":\n    3\n}\n", "events.done", "false",
				"{\n  \"cooldownSeconds\":\n    3,\n  \"events\": {\n    \"done\": false\n  }\n}\n"},
			{"a value is replaced in place",
				`{"cooldownSeconds": 3, "events": {"done": true}}`, "cooldownSeconds", "5",
				`{"cooldownSeconds": 5, "events": {"done": true}}`},
			{"a value of another type is replaced",
				"{\n  \"cooldownSeconds\": \"3\", // three\n}\n", "cooldownSeconds", "5",
				"{\n  \"cooldownSeconds\": 5, // three\n}\n"},
			{"a new key follows the last one, indented like it, and a comment stays on its line",
				"{\n\t\"cooldownSeconds\": 3 // three\n}\n", "desktopNotification.enabled", "true",
				"{\n\t\"cooldownSeconds\": 3, // three\n\t\"desktopNotification\": {\n\t\t\"enabled\": true\n\t}\n}\n"},
			{"a trailing comma stays a trailing comma",
				"{\n  \"cooldownSeconds\": 3,\n}\n", "sound.enabled", "false",
				"{\n  \"cooldownSeconds\": 3,\n  \"sound\": {\n    \"enabled\": false\n  },\n}\n"},
			{"a key is added to an object that exists",
				"{\n    \"events\": {\n        \"done\": true, /* yes */\n    },\n}\n", "events.error", "false",
				"{\n    \"events\": {\n        \"done\": true, /* yes */\n        \"error\": false,\n    },\n}\n"},
			{"a file on one line stays on one line",
				`{"cooldownSeconds":3}`, "events.done", "false",
				`{"cooldownSeconds":3,"events":{"done": false}}`},
			{"spaces inside the braces are kept",
				`{ "cooldownSeconds": 3 }`, "sound.default", "bell",
				`{ "cooldownSeconds": 3, "sound": {"default": "bell"} }`},
			{"a line comment at the end of a one-line object doesn't swallow the new key",
				"{ \"cooldownSeconds\": 3 // three\n}", "events.done", "false",
				"{ \"cooldownSeconds\": 3, // three\n  \"events\": {\n    \"done\": false\n  }\n}"},
			{"an empty object", `{}`, "cooldownSeconds", "5", `{"cooldownSeconds": 5}`},
			{"an empty object over two lines", "{\n}\n", "cooldownSeconds", "5", "{\n  \"cooldownSeconds\": 5\n}\n"},
			{"an empty object with a comment", "{\n  // nothing yet\n}\n", "cooldownSeconds", "5",
				"{\n  // nothing yet\n  \"cooldownSeconds\": 5\n}\n"},
			{"an Agent's setting, three levels down",
				"{\n  \"version\": 1\n}\n", "agents.claude-code.muted", "true",
				"{\n  \"version\": 1,\n  \"agents\": {\n    \"claude-code\": {\n      \"muted\": true\n    }\n  }\n}\n"},
			{"a byte order mark and CRLF line endings are kept",
				"\xEF\xBB\xBF{\r\n  \"cooldownSeconds\": 3\r\n}\r\n", "events.waiting", "false",
				"\xEF\xBB\xBF{\r\n  \"cooldownSeconds\": 3,\r\n  \"events\": {\r\n    \"waiting\": false\r\n  }\r\n}\r\n"},
			{"of a key written twice, the one that counts is changed",
				`{"cooldownSeconds": 1, "cooldownSeconds": 2}`, "cooldownSeconds", "5",
				`{"cooldownSeconds": 1, "cooldownSeconds": 5}`},
			{"an empty file becomes a new one", " \n", "cooldownSeconds", "5",
				"{\n  \"version\": 1,\n  \"cooldownSeconds\": 5\n}\n"},
		} {
			path := file(t, tc.before)
			if err := config.Set(path, tc.key, tc.value); err != nil {
				t.Errorf("%s: Set(%s, %s) failed: %v", tc.name, tc.key, tc.value, err)
				continue
			}
			if got := content(t, path); got != tc.want {
				t.Errorf("%s: Set(%s, %s)\n got %q\nwant %q", tc.name, tc.key, tc.value, got, tc.want)
			}
			// The file still loads, and the key has its new value.
			c, ps := config.Load(path)
			got, err := config.Get(c, tc.key)
			if want := tc.value; err != nil || fmt.Sprint(got) != want {
				t.Errorf("%s: after Set, Get(%s) = %v, %v; want %s", tc.name, tc.key, got, err, want)
			}
			for _, p := range ps {
				if p.Key == tc.key || p.Code == config.CodeParse {
					t.Errorf("%s: after Set, the file has the problem %+v", tc.name, p)
				}
			}
			// The same value again changes nothing: the file isn't even rewritten.
			blockWrites(t, path)
			if err := config.Set(path, tc.key, tc.value); err != nil || content(t, path) != tc.want {
				t.Errorf("%s: Set of the same value again: %v, file %q; want the file left as it is", tc.name, err, content(t, path))
			}
		}

		// A setting can't go under a key that the file gives another kind of value: the file is
		// the user's, and Set doesn't guess what they meant.
		path := file(t, `{"events": 5}`)
		if err := config.Set(path, "events.done", "false"); code(err) != config.CodeParse || content(t, path) != `{"events": 5}` {
			t.Errorf(`Set(events.done) in {"events": 5}: %v, file %q; want E_CONFIG_PARSE and no change`, err, content(t, path))
		}

		// A config file that is a link stays a link: the file it points to is the one changed.
		target := file(t, `{"cooldownSeconds": 3}`)
		link := filepath.Join(t.TempDir(), "config.json")
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("no symbolic links here: %v", err) // Windows without Developer Mode
		}
		if err := config.Set(link, "cooldownSeconds", "5"); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 || content(t, target) != `{"cooldownSeconds": 5}` {
			t.Errorf("after Set through a link: link mode %v (%v), target %q; want the link kept and the target changed", info.Mode(), err, content(t, target))
		}
		// A link to a file that isn't there yet: the file is made where the link points.
		absent := filepath.Join(t.TempDir(), "dotfiles", "agentbell.json")
		dangling := filepath.Join(t.TempDir(), "config.json")
		if err := os.Symlink(absent, dangling); err != nil {
			t.Fatal(err)
		}
		if err := config.Set(dangling, "cooldownSeconds", "5"); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Lstat(dangling); err != nil || info.Mode()&os.ModeSymlink == 0 || !strings.Contains(content(t, absent), `"cooldownSeconds": 5`) {
			t.Errorf("after Set through a link to no file: link mode %v (%v), target %q; want the link kept and the target made", info.Mode(), err, content(t, absent))
		}
	})

	t.Run("SPEC-001-AC-21 Set refuses a key or a value that isn't one, and leaves the file alone", func(t *testing.T) {
		const before = `{"cooldownSeconds": 3}`
		wav := filepath.Join(t.TempDir(), "ding.WAV")
		if err := os.WriteFile(wav, []byte("RIFF"), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct{ key, value, want string }{
			{"nosuch", "1", config.CodeKey},
			{"sound", "true", config.CodeKey},
			{"version", "2", config.CodeKey},
			{"agents.codex", "true", config.CodeKey},
			{"agents.codex.colour", "true", config.CodeKey},
			{"agents.Bad Id.muted", "true", config.CodeValue},
			{"cooldownSeconds", "61", config.CodeValue},
			{"cooldownSeconds", "-1", config.CodeValue},
			{"cooldownSeconds", "2.5", config.CodeValue},
			{"cooldownSeconds", "", config.CodeValue},
			{"events.done", "maybe", config.CodeValue},
			{"events.done", "TRUE", config.CodeValue},
			{"sound.enabled", "1", config.CodeValue},
			{"sound.default", "mp3.mp3", config.CodeValue},
			{"sound.default", "ding.wav", config.CodeValue},                                      // a relative path
			{"sound.default", filepath.Join(filepath.Dir(wav), "missing.wav"), config.CodeValue}, // no such file
			{"sound.default", strings.TrimSuffix(wav, ".WAV") + ".mp3", config.CodeValue},        // not a .wav name
			{"sound.error", filepath.Dir(wav), config.CodeValue},                                 // a folder
			{"sound.done", wav, ""},                                                              // ".WAV" is a .wav name
			{"sound.waiting", "bell", ""},
			{"cooldownSeconds", "60", ""},
			{"cooldownSeconds", "0", ""},
		} {
			path := file(t, before)
			err := config.Set(path, tc.key, tc.value)
			if code(err) != tc.want {
				t.Errorf("Set(%s, %q): %v; want code %q", tc.key, tc.value, err, tc.want)
			}
			if got := content(t, path); tc.want != "" && got != before {
				t.Errorf("Set(%s, %q) failed and left the file as %q; want it unchanged", tc.key, tc.value, got)
			}
		}
	})

	t.Run("SPEC-001-AC-24 Set that can't write says so, and leaves the old file and nothing else", func(t *testing.T) {
		// A folder where the file should be can't be replaced by a file.
		dir := t.TempDir()
		path := filepath.Join(dir, "config.json")
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := config.Set(path, "cooldownSeconds", "5"); code(err) != config.CodeParse {
			t.Errorf("Set onto a folder: %v; want E_CONFIG_PARSE (it can't be read as a file)", err)
		}
		// A file where a folder should be: the folder can't be made.
		blocked := filepath.Join(file(t, "x"), "agentbell", "config.json")
		if err := config.Set(blocked, "cooldownSeconds", "5"); code(err) != config.CodeWrite {
			t.Errorf("Set below a file: %v; want E_CONFIG_WRITE", err)
		}
		// The key's pattern is for help texts: it is not a key itself.
		for _, try := range []func() error{
			func() error { return config.Unset(file(t, `{}`), "agents.<agent-id>.muted") },
			func() error { _, err := config.Get(config.Config{}, "agents.<agent-id>.muted"); return err },
		} {
			if err := try(); code(err) != config.CodeKey {
				t.Errorf(`the key "agents.<agent-id>.muted": %v; want E_CONFIG_KEY`, err)
			}
		}
		// No folder at all (SPEC-001 EC-21).
		if err := config.Set("", "cooldownSeconds", "5"); code(err) != config.CodeWrite {
			t.Errorf(`Set(""): %v; want E_CONFIG_WRITE`, err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 {
			t.Errorf("the folder holds %v (%v); want nothing new", entries, err)
		}
	})

	t.Run("SPEC-001-AC-25 two writers at once never leave a broken file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.json")
		const rounds = 200
		var wg sync.WaitGroup
		problems := make(chan string, 2*rounds)
		// One writer counts cooldownSeconds up, the other switches events.done.
		writer := func(key string, value func(round int) string) {
			defer wg.Done()
			for round := range rounds {
				err := config.Set(path, key, value(round))
				// Windows may refuse to replace the file while the other writer reads it.
				if c := code(err); c != "" && (c != config.CodeWrite || runtime.GOOS != "windows") {
					problems <- fmt.Sprintf("Set(%s) in round %d: %v", key, round, err)
				}
				if _, ps := config.Load(path); len(ps) != 0 && (runtime.GOOS != "windows" || !unreadable(ps)) {
					problems <- fmt.Sprintf("after Set(%s) in round %d the file has problems: %+v", key, round, ps)
				}
			}
		}
		wg.Add(2)
		go writer("cooldownSeconds", func(round int) string { return fmt.Sprint(round % 61) })
		go writer("events.done", func(round int) string { return fmt.Sprint(round%2 == 0) })
		wg.Wait()
		close(problems)
		for p := range problems {
			t.Error(p)
		}

		c, ps := config.Load(path)
		if len(ps) != 0 {
			t.Fatalf("the file has problems at the end: %+v\n%s", ps, content(t, path))
		}
		// Each key holds a value its writer wrote. Both keys are there: the writers are in one
		// process, which takes turns (two processes may lose one change, SPEC-001 EC-15).
		fromFile := map[string]bool{}
		for _, s := range c.Settings() {
			fromFile[s.Key] = s.Source == config.SourceFile
		}
		if !fromFile["cooldownSeconds"] || !fromFile["events.done"] {
			t.Errorf("at the end the settings are %v; want cooldownSeconds and events.done both from the file", c.Settings())
		}
	})
}

// unreadable reports whether ps is the one problem of a file that couldn't be opened: on Windows,
// a file can't be read at the moment another writer replaces it.
func unreadable(ps []config.Problem) bool {
	return len(ps) == 1 && ps[0].Code == config.CodeParse && strings.Contains(ps[0].Message, "can't be read")
}

func TestUnset(t *testing.T) {
	t.Run("SPEC-001-AC-22 Unset takes its key out of the file, with its line, and nothing else", func(t *testing.T) {
		for _, tc := range []struct{ name, before, key, want string }{
			{"a key between two others goes with its line and the comment at its end; the comment above stays",
				"{\n  \"sound\": {\"enabled\": true},\n  // how long\n  \"cooldownSeconds\": 3, // three\n  \"events\": {\"done\": true} // all\n}\n", "cooldownSeconds",
				"{\n  \"sound\": {\"enabled\": true},\n  // how long\n  \"events\": {\"done\": true} // all\n}\n"},
			{"the last key takes the comma before it along",
				"{\n  \"sound\": {\"enabled\": true}, // on\n  \"cooldownSeconds\": 3 // three\n}\n", "cooldownSeconds",
				"{\n  \"sound\": {\"enabled\": true} // on\n}\n"},
			{"a trailing comma stays a trailing comma",
				"{\n  \"sound\": {\"enabled\": true},\n  \"cooldownSeconds\": 3,\n}\n", "cooldownSeconds",
				"{\n  \"sound\": {\"enabled\": true},\n}\n"},
			{"the first key", "{\n  \"cooldownSeconds\": 3,\n  \"sound\": {\"enabled\": true}\n}\n", "cooldownSeconds",
				"{\n  \"sound\": {\"enabled\": true}\n}\n"},
			{"the only key leaves an empty object", "{\n  \"cooldownSeconds\": 3\n}\n", "cooldownSeconds", "{\n}\n"},
			{"a key inside an object leaves the object", `{"events": {"done": false}, "cooldownSeconds": 3}`, "events.done",
				`{"events": {}, "cooldownSeconds": 3}`},
			{"on one line, first", `{ "cooldownSeconds": 3, "sound": {"enabled": true} }`, "cooldownSeconds",
				`{ "sound": {"enabled": true} }`},
			{"on one line, last", `{ "sound": {"enabled": true}, "cooldownSeconds": 3 }`, "cooldownSeconds",
				`{ "sound": {"enabled": true} }`},
			{"two keys on a line, the first goes", "{\n  \"cooldownSeconds\": 3, \"sound\": {\"enabled\": true}\n}\n", "cooldownSeconds",
				"{\n  \"sound\": {\"enabled\": true}\n}\n"},
			{"a block comment before the key on its line stays", "{\r\n  \"sound\": {\"enabled\": true},\r\n  /* wait */ \"cooldownSeconds\": 3\r\n}\r\n", "cooldownSeconds",
				"{\r\n  \"sound\": {\"enabled\": true}\r\n  /* wait */\r\n}\r\n"},
			{"CRLF line endings and a byte order mark are kept",
				"\xEF\xBB\xBF{\r\n  \"sound\": {\"enabled\": true},\r\n  \"cooldownSeconds\": 3\r\n}\r\n", "cooldownSeconds",
				"\xEF\xBB\xBF{\r\n  \"sound\": {\"enabled\": true}\r\n}\r\n"},
			{"an Agent's setting", `{"agents": {"codex": {"muted": true}}}`, "agents.codex.muted", `{"agents": {"codex": {}}}`},
			{"a comment over several lines after the key stays whole",
				"{\n  \"cooldownSeconds\": 3, /* a\n  b */\n  \"events\": {}\n}\n", "cooldownSeconds",
				"{\n  /* a\n  b */\n  \"events\": {}\n}\n"},
			{"the last key, after a space before the comma: no comma is left", `{"sound": {"enabled": true} , "cooldownSeconds": 3}`, "cooldownSeconds",
				`{"sound": {"enabled": true} }`},
			{"the last key, after a comment before the comma: no comma is left",
				"{\n  \"sound\": {\"enabled\": true} /* on */,\n  \"cooldownSeconds\": 3\n}\n", "cooldownSeconds",
				"{\n  \"sound\": {\"enabled\": true} /* on */\n}\n"},
			{"an object written twice: the key goes from each", `{"sound": {"enabled": false}, "sound": {"default": "bell"}}`, "sound.enabled",
				`{"sound": {}, "sound": {"default": "bell"}}`},
			{"a key written twice goes twice", `{"cooldownSeconds": 1, "sound": {"enabled": true}, "cooldownSeconds": 2}`, "cooldownSeconds",
				`{"sound": {"enabled": true}}`},
		} {
			path := file(t, tc.before)
			if err := config.Unset(path, tc.key); err != nil {
				t.Errorf("%s: Unset(%s) failed: %v", tc.name, tc.key, err)
				continue
			}
			if got := content(t, path); got != tc.want {
				t.Errorf("%s: Unset(%s)\n got %q\nwant %q", tc.name, tc.key, got, tc.want)
			}
			if _, ps := config.Load(path); len(ps) != 0 {
				t.Errorf("%s: after Unset the file has problems: %+v", tc.name, ps)
			}
			// Once the key is gone, Unset changes nothing: the file isn't even rewritten.
			blockWrites(t, path)
			if err := config.Unset(path, tc.key); err != nil || content(t, path) != tc.want {
				t.Errorf("%s: Unset again: %v, file %q; want the file left as it is", tc.name, err, content(t, path))
			}
		}

		// A key the file never had, in a file that has other things or nothing: no change, and
		// no file where there was none.
		for _, before := range []string{`{"sound": 5, "events": {}}`, "", "  \n"} {
			path := file(t, before)
			for _, key := range []string{"cooldownSeconds", "sound.default", "events.done", "agents.codex.muted"} {
				if err := config.Unset(path, key); err != nil || content(t, path) != before {
					t.Errorf("Unset(%s) in %q: %v, file %q; want no change", key, before, err, content(t, path))
				}
			}
		}
		missing := filepath.Join(t.TempDir(), "agentbell", "config.json")
		if err := config.Unset(missing, "cooldownSeconds"); err != nil {
			t.Errorf("Unset with no file: %v; want no error", err)
		}
		if _, err := os.Stat(filepath.Dir(missing)); !os.IsNotExist(err) {
			t.Errorf("Unset with no file made its folder (%v)", err)
		}

		for _, key := range []string{"nosuch", "sound", "version", "agents.codex", "agents.Bad Id.muted"} {
			if err := config.Unset(file(t, `{}`), key); code(err) != config.CodeKey {
				t.Errorf("Unset(%s): %v; want E_CONFIG_KEY", key, err)
			}
		}
	})
}

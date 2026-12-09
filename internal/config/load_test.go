// SPDX-License-Identifier: MIT

package config_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/config"
)

// The configuration of a machine with no config file (SPEC-001 §3.1), as describe prints it.
const defaults = "version=1 sound=true default=chime done=- waiting=- error=- desktop=false events=true,true,true cooldown=3 agents="

// describe prints every setting of c on one line, so a test can compare a whole Config at once.
func describe(c config.Config) string {
	ref := func(r *config.SoundRef) string {
		if r == nil {
			return "-"
		}
		return string(*r)
	}
	var agents []string
	for id, a := range c.Agents {
		agents = append(agents, fmt.Sprintf("%s:%t", id, a.Muted))
	}
	slices.Sort(agents)
	return fmt.Sprintf("version=%d sound=%t default=%s done=%s waiting=%s error=%s desktop=%t events=%t,%t,%t cooldown=%d agents=%s",
		c.Version, c.Sound.Enabled, c.Sound.Default, ref(c.Sound.Done), ref(c.Sound.Waiting), ref(c.Sound.Error),
		c.DesktopNotification.Enabled, c.Events.Done, c.Events.Waiting, c.Events.Error, c.CooldownSeconds,
		strings.Join(agents, ","))
}

// problems prints ps as "key code" pairs, in order.
func problems(ps []config.Problem) string {
	var out []string
	for _, p := range ps {
		out = append(out, fmt.Sprintf("%q %s", p.Key, p.Code))
	}
	return strings.Join(out, "; ")
}

// file writes content as a config file in a new folder and returns its path.
func file(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad(t *testing.T) {
	t.Run("SPEC-001-AC-15 Load gives the defaults for an empty file, and reads a BOM, comments and trailing commas", func(t *testing.T) {
		commented := `// my settings
{
  /* which sounds */
  "sound": {
    "enabled": false, // quiet
    "done": "bell",
  },
  "desktopNotification": { "enabled": true, },
  "events": { "waiting": false },
  "cooldownSeconds": 0,
  "agents": { "codex": { "muted": true }, "gemini-cli": {} },
}
`
		for _, tc := range []struct{ name, content, want string }{
			{"an empty file", "", defaults},
			{"white space only", " \r\n\t\n", defaults},
			{"a BOM, then JSON", "\uFEFF" + `{"cooldownSeconds": 7, "sound": {"default": "bell"}}`,
				"version=1 sound=true default=bell done=- waiting=- error=- desktop=false events=true,true,true cooldown=7 agents="},
			{"comments and trailing commas", commented,
				"version=1 sound=false default=chime done=bell waiting=- error=- desktop=true events=true,false,true cooldown=0 agents=codex:true,gemini-cli:false"},
			{"comments, with CRLF line endings", strings.ReplaceAll(commented, "\n", "\r\n"),
				"version=1 sound=false default=chime done=bell waiting=- error=- desktop=true events=true,false,true cooldown=0 agents=codex:true,gemini-cli:false"},
		} {
			c, ps := config.Load(file(t, tc.content))
			if got := describe(c); got != tc.want || len(ps) != 0 {
				t.Errorf("%s:\n got %s\nwant %s\nproblems: %s (want none)", tc.name, got, tc.want, problems(ps))
			}
		}

		// No file at all, and no folder to look in (SPEC-001 EC-21), are the defaults too.
		for _, path := range []string{filepath.Join(t.TempDir(), "nowhere", "config.json"), ""} {
			c, ps := config.Load(path)
			if got := describe(c); got != defaults || len(ps) != 0 {
				t.Errorf("Load(%q):\n got %s\nwant %s\nproblems: %s (want none)", path, got, defaults, problems(ps))
			}
		}
	})

	t.Run("SPEC-001-AC-17 Load replaces a value it can't use by the default, ignores an unknown key, and reports both", func(t *testing.T) {
		c, ps := config.Load(file(t, `{
  "colour": 1,
  "cooldownSeconds": 99,
  "events": {"done": "yes"},
  "agents": {"Bad Id": {"muted": true}}
}`))
		if got := describe(c); got != defaults {
			t.Errorf("got %s\nwant the defaults: %s", got, defaults)
		}
		want := `"colour" E_CONFIG_KEY; "cooldownSeconds" E_CONFIG_VALUE; "events.done" E_CONFIG_VALUE; "agents.Bad Id" E_CONFIG_VALUE`
		if got := problems(ps); got != want {
			t.Errorf("problems:\n got %s\nwant %s", got, want)
		}

		// Every other way a file's value can be wrong. What can be used still is.
		mp3 := filepath.Join(t.TempDir(), "SECRET-VALUE.mp3")
		c, ps = config.Load(file(t, `{
  "version": "SECRET-VALUE",
  "sound": {"enabled": 1, "default": "SECRET-VALUE", "done": "sounds/SECRET-VALUE.wav", "waiting": `+quote(mp3)+`, "error": null, "volume": 3},
  "desktopNotification": "SECRET-VALUE",
  "events": {"waiting": false, "error": 0, "paused": true},
  "cooldownSeconds": 2.5,
  "agents": {"codex": {"muted": "SECRET-VALUE", "colour": 1}, "gemini-cli": true, "kiro": {"muted": true}}
}`))
		wantConfig := "version=1 sound=true default=chime done=- waiting=- error=- desktop=false events=true,false,true cooldown=3 agents=codex:false,kiro:true"
		if got := describe(c); got != wantConfig {
			t.Errorf("got %s\nwant %s", got, wantConfig)
		}
		want = `"version" E_CONFIG_VALUE; "sound.enabled" E_CONFIG_VALUE; "sound.default" E_CONFIG_VALUE; "sound.done" E_CONFIG_VALUE; ` +
			`"sound.waiting" E_CONFIG_VALUE; "sound.error" E_CONFIG_VALUE; "sound.volume" E_CONFIG_KEY; "desktopNotification" E_CONFIG_VALUE; ` +
			`"events.error" E_CONFIG_VALUE; "events.paused" E_CONFIG_KEY; "cooldownSeconds" E_CONFIG_VALUE; ` +
			`"agents.codex.muted" E_CONFIG_VALUE; "agents.codex.colour" E_CONFIG_KEY; "agents.gemini-cli" E_CONFIG_VALUE`
		if got := problems(ps); got != want {
			t.Errorf("problems:\n got %s\nwant %s", got, want)
		}
		// A message is in AgentBell's own words: it never repeats what the file holds.
		for _, p := range ps {
			if p.Message == "" || strings.Contains(p.Message, "SECRET-VALUE") {
				t.Errorf("the message of %q is %q; want words of AgentBell's own, without the file's value", p.Key, p.Message)
			}
		}

		// A file that isn't settings at all: the defaults, and one problem for the whole file.
		for name, content := range map[string]string{
			"cut short":     `{ "sound": `,
			"not JSON":      `SECRET-VALUE = 1`,
			"not an object": `["SECRET-VALUE"]`,
			"only a comment": `// SECRET-VALUE
`,
		} {
			c, ps := config.Load(file(t, content))
			if got := describe(c); got != defaults || problems(ps) != `"" E_CONFIG_PARSE` || strings.Contains(ps[0].Message, "SECRET-VALUE") {
				t.Errorf("%s:\n got %s\nwant the defaults\nproblems: %+v; want one E_CONFIG_PARSE for the whole file, without the file's text", name, got, ps)
			}
		}
		// So is a file that can't be read: here, a folder in its place.
		c, ps = config.Load(t.TempDir())
		if got := describe(c); got != defaults || problems(ps) != `"" E_CONFIG_PARSE` {
			t.Errorf("a folder in the file's place:\n got %s\nwant the defaults\nproblems: %+v; want one E_CONFIG_PARSE", got, ps)
		}
	})

	t.Run("SPEC-001-AC-18 Load reads the keys it knows from a file of a newer version, with a warning", func(t *testing.T) {
		c, ps := config.Load(file(t, `{"version": 2, "cooldownSeconds": 5, "newThing": true}`))
		want := "version=1 sound=true default=chime done=- waiting=- error=- desktop=false events=true,true,true cooldown=5 agents="
		if got := describe(c); got != want {
			t.Errorf("got %s\nwant %s", got, want)
		}
		if got, want := problems(ps), `"" E_CONFIG_NEWER; "newThing" E_CONFIG_KEY`; got != want {
			t.Errorf("problems:\n got %s\nwant %s", got, want)
		}

		// The version this release writes is no problem.
		if _, ps := config.Load(file(t, `{"version": 1}`)); len(ps) != 0 {
			t.Errorf(`{"version": 1}: problems %s; want none`, problems(ps))
		}
	})
}

// quote writes s as a JSON string.
func quote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}

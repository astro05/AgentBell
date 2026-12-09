// SPDX-License-Identifier: MIT

package setuptest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/setup/edit"
)

// recorder takes the suite's complaints instead of failing the test that runs it.
type recorder struct {
	*testing.T
	said []string
}

func (r *recorder) Errorf(format string, args ...any) {
	r.said = append(r.said, fmt.Sprintf(format, args...))
}

// The settings of a user, with things in them that are none of AgentBell's business.
const (
	userJSON  = "{\n  \"model\": \"opus\",\n  \"env\": { \"API_KEY\": \"secret\" },\n  \"hooks\": {\n    \"Stop\": [\n      { \"command\": \"say done\" }\n    ]\n  }\n}\n"
	userJSONC = "{\n  // my settings\n  \"model\": \"opus\", /* the big one */\n  \"hooks\": {\n    \"Stop\": [\n      { \"command\": \"say done\" }, // mine\n    ],\n  },\n}\n"
	userTOML  = "# mine\nmodel = \"o\"\n\n[[hooks]]\nevent = \"Stop\"\ncommand = \"say done\" # keep\n"
	userYAML  = "# mine\nmodel: o\ndark-mode: true\n"
)

func TestRun(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-45 every correct Integration passes the suite, and a faulty one doesn't", func(t *testing.T) {
		fakes := map[string]*Fake{
			"json":   {ID: "fake-json", Name: "Fake JSON", Format: edit.FormatJSON, Argv: true, File: ".fake-json/settings.json"},
			"line":   {ID: "fake-line", Name: "Fake Line", Format: edit.FormatJSON, File: ".fake-line/settings.json"},
			"jsonc":  {ID: "fake-jsonc", Name: "Fake JSONC", Format: edit.FormatJSONC, File: ".fake-jsonc/settings.json"},
			"toml":   {ID: "fake-toml", Name: "Fake TOML", Format: edit.FormatTOML, File: ".fake-toml/config.toml"},
			"yaml":   {ID: "fake-yaml", Name: "Fake YAML", Format: edit.FormatYAML, File: ".fake-yaml/conf.yml"},
			"script": {ID: "fake-script", Name: "Fake Script", Format: edit.FormatScript, File: ".fake-script/hooks/done"},
			"own":    {ID: "fake-own", Name: "Fake Own", Format: edit.FormatOwn, File: ".fake-own/hooks/agentbell.js"},
			"trust":  {ID: "fake-trust", Name: "Fake Trust", Format: edit.FormatJSON, File: ".fake-trust/hooks.json", Trust: true},
		}
		file := func(kind string, content []byte) map[string][]byte {
			return map[string][]byte{fakes[kind].File: content}
		}
		for _, tc := range []struct {
			kind string
			fx   Fixture
		}{
			{"json", Fixture{Name: "no file"}},
			{"json", Fixture{Name: "the user's settings", Files: file("json", []byte(userJSON))}},
			{"json", Fixture{Name: "4 spaces and CRLF", Files: file("json", []byte(strings.ReplaceAll(strings.ReplaceAll(userJSON, "  ", "    "), "\n", "\r\n")))}},
			{"json", Fixture{Name: "an empty object", Files: file("json", []byte("{}"))}},
			{"json", Fixture{Name: "broken", Files: file("json", []byte("{\"hooks\": [")), WantChecks: []string{CheckBroken}}},
			{"line", Fixture{Name: "the user's settings", Files: file("line", []byte(userJSON))}},
			{"jsonc", Fixture{Name: "comments and trailing commas", Files: file("jsonc", []byte(userJSONC))}},
			{"jsonc", Fixture{Name: "broken", Files: file("jsonc", []byte("{ \"a\": ")), WantChecks: []string{CheckBroken}}},
			{"toml", Fixture{Name: "no file"}},
			{"toml", Fixture{Name: "the user's settings", Files: file("toml", []byte(userTOML))}},
			{"toml", Fixture{Name: "no final newline", Files: file("toml", []byte(strings.TrimSuffix(userTOML, "\n")))}},
			{"toml", Fixture{Name: "an empty file", Files: file("toml", []byte{})}},
			{"yaml", Fixture{Name: "the user's settings", Files: file("yaml", []byte(userYAML))}},
			{"script", Fixture{Name: "no file"}},
			{"script", Fixture{Name: "the user's script", Files: file("script", []byte("#!/bin/sh\n# mine\necho done\n"))}},
			{"own", Fixture{Name: "no file"}},
			{"trust", Fixture{Name: "no file", WantChecks: []string{CheckNeedsTrust}}},
		} {
			rec := &recorder{T: t}
			run(rec, fakes[tc.kind], tc.fx)
			for _, complaint := range rec.said {
				t.Errorf("a correct Integration: %s", complaint)
			}
		}

		// Removal that leaves a trailing comma behind: the file is not what the fixture was.
		faulty := &Fake{ID: "fake-faulty", Name: "Fake Faulty", Format: edit.FormatJSONC, File: ".fake-faulty/settings.json", Faulty: true}
		const before = "{\n  \"model\": \"opus\"\n}\n"
		rec := &recorder{T: t}
		run(rec, faulty, Fixture{Name: "the user's settings", Files: map[string][]byte{faulty.File: []byte(before)}})
		// The comma stands where the fixture has its second line break: byte 19.
		const want = "fake-faulty, fixture the user's settings: after uninstall .fake-faulty/settings.json differs from the fixture at byte 19"
		if len(rec.said) == 0 || rec.said[0] != want {
			t.Errorf("the faulty Integration: the suite said %q; want first %q", rec.said, want)
		}
		// A fixture that is said to be broken and isn't: the suite notices.
		rec = &recorder{T: t}
		run(rec, fakes["json"], Fixture{Name: "not broken", Files: file("json", []byte("{}")), WantChecks: []string{CheckBroken}})
		if len(rec.said) == 0 || !strings.Contains(rec.said[0], "want E_PARSE") {
			t.Errorf("a fixture wrongly called broken: the suite said %q; want it to miss E_PARSE", rec.said)
		}
	})
}

// SPDX-License-Identifier: MIT

package edit_test

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/setup/edit"
)

// A small Hook entry, so that the expected files below stay readable.
const smallEntry = `{"command":"agentbell notify --agent fake","timeout":10}`

func isSmall(elem []byte) bool { return string(elem) == smallEntry }

func TestJSON(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-06 a strict JSON file stays strict JSON", func(t *testing.T) {
		trailingComma := regexp.MustCompile(`,\s*[}\]]`)
		for name, fixture := range map[string]string{
			"2 spaces":     settings,
			"one line":     `{"hooks":{"Stop":[{"command":"say done"}]},"model":"opus"}`,
			"empty object": "{}",
			"no file":      "",
			"user's hooks": "{\n\t\"hooks\": {\n\t\t\"Stop\": [\n\t\t\t{\"command\": \"say done\"}\n\t\t]\n\t}\n}\n",
			"CRLF":         strings.ReplaceAll(settings, "\n", "\r\n"),
		} {
			var before []byte
			if fixture != "" {
				before = []byte(fixture)
			}
			got := string(withHook(t, file{name, edit.FormatJSON, before}, before))
			var whole map[string]any
			if err := json.Unmarshal([]byte(got), &whole); err != nil {
				t.Errorf("%s: encoding/json can't read the result: %v\n%s", name, err, got)
			}
			if strings.Contains(got, "//") || strings.Contains(got, "/*") || trailingComma.MatchString(got) {
				t.Errorf("%s: the result has a comment or a trailing comma:\n%s", name, got)
			}
		}

		// A strict JSON file with a comment or a trailing comma in it is refused, not repaired.
		for _, broken := range []string{"{\n  // mine\n  \"a\": 1\n}", "{\"a\": [1, 2,]}"} {
			if _, err := edit.OpenJSON([]byte(broken), edit.FormatJSON); codeOf(err) != edit.CodeParse {
				t.Errorf("OpenJSON(%q) as strict JSON returned %v; want E_PARSE", broken, err)
			}
		}
	})

	t.Run("SPEC-Setup-001-AC-07 a file that can't be read is refused with the line and column", func(t *testing.T) {
		for _, tc := range []struct {
			text   string
			format edit.Format
			want   string
		}{
			{"{\"hooks\": [", edit.FormatJSON, "line 1, column 11 (E_PARSE)"},
			{"{\n  \"a\": 1,\n  \"b\": oops\n}\n", edit.FormatJSON, "line 3, column 8 (E_PARSE)"},
			{"{\n  \"a\": 1,\n  \"b\": oops\n}\n", edit.FormatJSONC, "line 3, column 8 (E_PARSE)"},
			{"[1, 2]", edit.FormatJSON, "line 1, column 1: its top level is not an object { … } (E_PARSE)"},
			{"// mine\n  [1, 2]", edit.FormatJSONC, "line 2, column 3: its top level is not an object { … } (E_PARSE)"},
		} {
			_, err := edit.OpenJSON([]byte(tc.text), tc.format)
			if err == nil || err.Error() != tc.want {
				t.Errorf("OpenJSON(%q, %s) returned %v; want %q", tc.text, tc.format, err, tc.want)
			}
		}
	})

	t.Run("SPEC-Setup-001-AC-42 an entry is written in the file's own style, and goes without a trace", func(t *testing.T) {
		for _, tc := range []struct {
			name, before, want string
			format             edit.Format
		}{
			{"2 spaces, a list over several lines",
				"{\n  \"hooks\": {\n    \"Stop\": [\n      {\"command\": \"say done\"}\n    ]\n  }\n}\n",
				"{\n  \"hooks\": {\n    \"Stop\": [\n      {\"command\": \"say done\"},\n      {\n        \"command\": \"agentbell notify --agent fake\",\n        \"timeout\": 10\n      }\n    ]\n  }\n}\n",
				edit.FormatJSON},
			{"4 spaces, a new list",
				"{\n    \"hooks\": {\n        \"Start\": []\n    }\n}\n",
				"{\n    \"hooks\": {\n        \"Start\": [],\n        \"Stop\": [\n            {\n                \"command\": \"agentbell notify --agent fake\",\n                \"timeout\": 10\n            }\n        ]\n    }\n}\n",
				edit.FormatJSON},
			{"tabs, new objects",
				"{\n\t\"model\": \"opus\"\n}\n",
				"{\n\t\"model\": \"opus\",\n\t\"hooks\": {\n\t\t\"Stop\": [\n\t\t\t{\n\t\t\t\t\"command\": \"agentbell notify --agent fake\",\n\t\t\t\t\"timeout\": 10\n\t\t\t}\n\t\t]\n\t}\n}\n",
				edit.FormatJSON},
			{"CRLF",
				"{\r\n  \"hooks\": {\r\n    \"Stop\": [\r\n      {\"command\": \"say done\"}\r\n    ]\r\n  }\r\n}\r\n",
				"{\r\n  \"hooks\": {\r\n    \"Stop\": [\r\n      {\"command\": \"say done\"},\r\n      {\r\n        \"command\": \"agentbell notify --agent fake\",\r\n        \"timeout\": 10\r\n      }\r\n    ]\r\n  }\r\n}\r\n",
				edit.FormatJSON},
			{"a list on one line",
				"{\n  \"hooks\": {\n    \"Stop\": [{\"command\": \"say done\"}, {\"command\": \"beep\"}]\n  }\n}\n",
				"{\n  \"hooks\": {\n    \"Stop\": [{\"command\": \"say done\"}, {\"command\": \"beep\"}, " + smallEntry + "]\n  }\n}\n",
				edit.FormatJSON},
			{"a list of one on one line",
				"{\n  \"hooks\": {\"Stop\": [{\"command\": \"say done\"}]}\n}\n",
				"{\n  \"hooks\": {\"Stop\": [{\"command\": \"say done\"}, " + smallEntry + "]}\n}\n",
				edit.FormatJSON},
			{"a file on one line without spaces",
				`{"hooks":{"Start":[1,2]},"model":"opus"}`,
				`{"hooks":{"Start":[1,2],"Stop":[` + smallEntry + `]},"model":"opus"}`,
				edit.FormatJSON},
			{"an empty list over two lines",
				"{\n  \"hooks\": {\n    \"Stop\": [\n    ]\n  }\n}\n",
				"{\n  \"hooks\": {\n    \"Stop\": [\n      {\n        \"command\": \"agentbell notify --agent fake\",\n        \"timeout\": 10\n      }\n    ]\n  }\n}\n",
				edit.FormatJSON},
			{"JSONC, trailing commas and a comment after the last entry",
				"{\n  \"hooks\": {\n    \"Stop\": [\n      {\"command\": \"say done\"}, // mine   \n    ],\n  },\n}\n",
				"{\n  \"hooks\": {\n    \"Stop\": [\n      {\"command\": \"say done\"}, // mine\n      {\n        \"command\": \"agentbell notify --agent fake\",\n        \"timeout\": 10\n      },   \n    ],\n  },\n}\n",
				edit.FormatJSONC},
			{"JSONC, a block comment before the closing bracket",
				"{\n  \"hooks\": {\n    \"Stop\": [\n      {\"command\": \"say done\"} /* mine */ \n    ]\n  }\n}\n",
				"{\n  \"hooks\": {\n    \"Stop\": [\n      {\"command\": \"say done\"}, /* mine */\n      {\n        \"command\": \"agentbell notify --agent fake\",\n        \"timeout\": 10\n      } \n    ]\n  }\n}\n",
				edit.FormatJSONC},
			{"JSONC, an empty object that holds a comment",
				"{\n  // nothing yet\n}\n",
				"{\n  // nothing yet\n  \"hooks\": {\n    \"Stop\": [\n      {\n        \"command\": \"agentbell notify --agent fake\",\n        \"timeout\": 10\n      }\n    ]\n  }\n}\n",
				edit.FormatJSONC},
		} {
			doc, err := edit.OpenJSON([]byte(tc.before), tc.format)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if err := doc.Append("/hooks/Stop", []byte(smallEntry)); err != nil {
				t.Fatalf("%s: Append: %v", tc.name, err)
			}
			if got := string(doc.Bytes()); got != tc.want {
				t.Errorf("%s: with the entry the file is\n%q\nwant\n%q", tc.name, got, tc.want)
			}
			if _, err := edit.OpenJSON(doc.Bytes(), tc.format); err != nil {
				t.Errorf("%s: the result can't be read: %v", tc.name, err)
			}
			n, err := doc.RemoveWhere("/hooks/Stop", isSmall, []byte(tc.before))
			if got := string(doc.Bytes()); n != 1 || err != nil || got != tc.before {
				t.Errorf("%s: RemoveWhere took out %d (%v) and left\n%q\nwant one, and\n%q", tc.name, n, err, got, tc.before)
			}
		}
	})

	t.Run("SPEC-Setup-001-AC-42 an entry never lands in a comment", func(t *testing.T) {
		for _, before := range []string{
			"{\"hooks\": {\"Stop\": [{\"a\":1} // mine\n]}}",
			"{\"hooks\": {\"Stop\": [1, 2 // mine\n]}}",
			"{\"hooks\": {\"Stop\": [1, // mine\n]}}",
			"{\"hooks\": {\"Stop\": [1 /* mine */]}}",
			"{\"hooks\": {\"Start\": 1 // mine\n}}",
			"{\"hooks\": {\"Start\": [] // mine\n }}",
			"{\"model\": \"opus\" // mine\n}",
			"{ // mine\n}",
			"{\"hooks\": {\"Stop\": [ // mine\n]}}",
			"{\"hooks\":{\"Stop\":[]},\"model\":\"opus\"}\n", // on one line, with a line break at its end
		} {
			doc, err := edit.OpenJSON([]byte(before), edit.FormatJSONC)
			if err != nil {
				t.Fatalf("%q: %v", before, err)
			}
			had := len(doc.Elements("/hooks/Stop"))
			if err := doc.Append("/hooks/Stop", []byte(smallEntry)); err != nil {
				t.Errorf("%q: Append returned %v", before, err)
				continue
			}
			after := doc.Bytes()
			again, err := edit.OpenJSON(after, edit.FormatJSONC)
			if err != nil {
				t.Errorf("%q: after Append the file can't be read: %v\n%s", before, err, after)
				continue
			}
			if now := again.Elements("/hooks/Stop"); len(now) != had+1 || !isSmall(now[had]) {
				t.Errorf("%q: after Append the list holds %q; want the entry as its last\n%s", before, now, after)
			}
			if !strings.Contains(string(after), "mine") && strings.Contains(before, "mine") {
				t.Errorf("%q: the comment is gone:\n%s", before, after)
			}
			if n, err := again.RemoveWhere("/hooks/Stop", isSmall, []byte(before)); n != 1 || err != nil || string(again.Bytes()) != before {
				t.Errorf("%q: RemoveWhere took out %d (%v) and left\n%q\nwant the file as it was", before, n, err, again.Bytes())
			}
		}
		oneLine, err := edit.OpenJSON([]byte("{\"hooks\":{\"Stop\":[]},\"model\":\"opus\"}\n"), edit.FormatJSON)
		if err != nil {
			t.Fatal(err)
		}
		if err := oneLine.Append("/hooks/Stop", []byte(smallEntry)); err != nil || string(oneLine.Bytes()) != "{\"hooks\":{\"Stop\":["+smallEntry+"]},\"model\":\"opus\"}\n" {
			t.Errorf("a file on one line with a line break at its end became (%v)\n%q\nwant the entry on that line", err, oneLine.Bytes())
		}
	})

	t.Run("SPEC-Setup-001-AC-42 entries go one by one, wherever they stand", func(t *testing.T) {
		const before = "{\n  \"Stop\": [\n    " + smallEntry + ",\n    {\"command\": \"say done\"},\n    " + smallEntry + "\n  ]\n}\n"
		const want = "{\n  \"Stop\": [\n    {\"command\": \"say done\"}\n  ]\n}\n"
		doc, err := edit.OpenJSON([]byte(before), edit.FormatJSON)
		if err != nil {
			t.Fatal(err)
		}
		n, err := doc.RemoveWhere("/Stop", isSmall, []byte(before))
		if got := string(doc.Bytes()); n != 2 || err != nil || got != want {
			t.Errorf("RemoveWhere took out %d (%v) and left\n%q\nwant two, and\n%q", n, err, got, want)
		}
		// Nothing to take out: nothing changes.
		if n, err := doc.RemoveWhere("/Stop", isSmall, nil); n != 0 || err != nil || string(doc.Bytes()) != want {
			t.Errorf("a second RemoveWhere took out %d (%v); want none and the same file", n, err)
		}
		if n, err := doc.RemoveWhere("/hooks/Stop", isSmall, nil); n != 0 || err != nil {
			t.Errorf("RemoveWhere on a list that isn't there took out %d (%v); want none", n, err)
		}
	})

	t.Run("SPEC-Setup-001-AC-08 a setting that is something else is a conflict", func(t *testing.T) {
		for before, want := range map[string]string{
			`{"hooks": "off"}`:           `"hooks" is not an object { … } (E_CONFLICT)`,
			`{"hooks": {"Stop": "off"}}`: `"hooks.Stop" is not a list [ … ] (E_CONFLICT)`,
		} {
			doc, err := edit.OpenJSON([]byte(before), edit.FormatJSON)
			if err != nil {
				t.Fatal(err)
			}
			if err := doc.Append("/hooks/Stop", []byte(smallEntry)); err == nil || err.Error() != want || string(doc.Bytes()) != before {
				t.Errorf("Append to %s returned %v and left %s; want %q and the same file", before, err, doc.Bytes(), want)
			}
		}
	})
}

// codeOf is the code of an error of the edit package; "" for another error or none.
func codeOf(err error) string {
	var coded *edit.Error
	if errors.As(err, &coded) {
		return coded.Code
	}
	return ""
}

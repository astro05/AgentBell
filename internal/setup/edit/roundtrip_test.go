// SPDX-License-Identifier: MIT

package edit_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/setup/edit"
)

// What the tests' stand-in for an Integration writes: one Hook for the Agent "fake".
const (
	fakeEntry = `{"hooks":[{"type":"command","command":"agentbell notify --agent fake --event done"}]}`
	fakeTOML  = "[[hooks]]\nevent = \"Stop\"\ncommand = \"agentbell notify --agent fake --event done\"\n"
	fakeYAML  = "notifications-command: agentbell notify --agent fake\n"
	fakeLine  = "agentbell notify --agent fake --event done\n"
	fakeOwn   = "// agentbell: the plugin for the fake Agent\n"
)

// isFake is the Marker of the entry above, as an Integration would look for it.
func isFake(elem []byte) bool {
	return bytes.Contains(elem, []byte(`"agentbell notify --agent fake`))
}

// file is one fixture: a file of an Agent as the user has it.
type file struct {
	name   string
	format edit.Format
	before []byte // nil: there is no file
}

// withHook is f's content with the fake Agent's Hook in it.
func withHook(t *testing.T, f file, now []byte) []byte {
	t.Helper()
	var out []byte
	var err error
	switch f.format {
	case edit.FormatJSON, edit.FormatJSONC:
		var doc *edit.JSONDoc
		if doc, err = edit.OpenJSON(now, f.format); err == nil {
			err = doc.Append("/hooks/Stop", []byte(fakeEntry))
			out = doc.Bytes()
		}
	case edit.FormatTOML:
		out, err = edit.SetBlock(now, fakeTOML, edit.BlockAtEnd, edit.CheckTOML)
	case edit.FormatYAML:
		out, err = edit.SetBlock(now, fakeYAML, edit.BlockAtEnd, edit.CheckYAML)
	case edit.FormatScript:
		if now == nil {
			now = []byte("#!/bin/sh\n")
		}
		out, err = edit.SetBlock(now, fakeLine, edit.BlockAfterFirstLine, nil)
	case edit.FormatOwn:
		out = []byte(fakeOwn)
	}
	if err != nil {
		t.Fatalf("%s: adding the Hook: %v", f.name, err)
	}
	return out
}

// withoutHook is now without the fake Agent's Hook; nil when the file is to go. backup is the
// file as it was before the Hook, nil when there was none.
func withoutHook(t *testing.T, f file, now, backup []byte) []byte {
	t.Helper()
	switch f.format {
	case edit.FormatJSON, edit.FormatJSONC:
		doc, err := edit.OpenJSON(now, f.format)
		if err != nil {
			t.Fatalf("%s: reading the file with the Hook: %v", f.name, err)
		}
		if _, err := doc.RemoveWhere("/hooks/Stop", isFake, backup); err != nil {
			t.Fatalf("%s: removing the Hook: %v", f.name, err)
		}
		return doc.Bytes()
	case edit.FormatOwn:
		return nil
	}
	out := edit.RemoveBlock(now)
	// A file AgentBell made holds nothing else: for a script, its shebang line.
	if backup == nil && (len(out) == 0 || string(out) == "#!/bin/sh\n") {
		return nil
	}
	return out
}

// roundTrip sets f up in a folder of its own and uninstalls it again, through Apply. check
// sees the file with the Hook in it.
func roundTrip(t *testing.T, f file, check func(with []byte)) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings")
	if f.before != nil {
		if err := os.WriteFile(path, f.before, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	apply := func(step string, before, after []byte) {
		t.Helper()
		// As Setup does it: a file that holds the Hook already is not backed up.
		c := edit.Change{Path: path, Format: f.format, Before: before, After: after, Mode: 0o644, NoBackup: step != "setup"}
		if r := edit.Apply([]edit.Change{c}, edit.ApplyOptions{})[0]; r.Err != nil {
			t.Fatalf("%s: %s: %v", f.name, step, r.Err)
		}
	}

	with := withHook(t, f, f.before)
	apply("setup", f.before, with)
	if got := read(t, path); !bytes.Equal(got, with) || !bytes.Contains(got, []byte("agentbell")) {
		t.Fatalf("%s: after setup the file holds %q; want %q", f.name, got, with)
	}
	backup := read(t, path+edit.BackupSuffix)
	wantBackup := f.before
	if f.format == edit.FormatOwn {
		wantBackup = nil // a file that is AgentBell's own has no backup
	}
	if !same(backup, wantBackup) {
		t.Errorf("%s: after setup the backup holds %q; want %q", f.name, backup, wantBackup)
	}
	if check != nil {
		check(with)
	}

	apply("uninstall", with, withoutHook(t, f, with, backup))
	if got := read(t, path); !same(got, f.before) {
		t.Errorf("%s: after uninstall the file holds %q; want it as it was, %q", f.name, got, f.before)
	}
	if left := read(t, path+edit.BackupSuffix); left != nil {
		t.Errorf("%s: the backup is still there after uninstall; it matched the file, so want it deleted", f.name)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) > 1 || (f.before == nil && len(entries) != 0) {
		t.Errorf("%s: %d files are left in the folder; want only the fixture", f.name, len(entries))
	}
}

// read is the content of path; nil when there is no such file.
func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	if b == nil {
		b = []byte{}
	}
	return b
}

// same compares two files, where nil is "no file" and not an empty one.
func same(a, b []byte) bool { return (a == nil) == (b == nil) && bytes.Equal(a, b) }

// The settings of a user, in strict JSON with two spaces.
const settings = `{
  "model": "opus",
  "permissions": {
    "allow": ["Bash(ls:*)"]
  }
}
`

func TestRoundTrip(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-04 setup and then uninstall give every file back byte for byte", func(t *testing.T) {
		crlf := strings.ReplaceAll(settings, "\n", "\r\n")
		for _, f := range []file{
			{"JSON, 2 spaces", edit.FormatJSON, []byte(settings)},
			{"JSON, 4 spaces", edit.FormatJSON, []byte(strings.ReplaceAll(settings, "  ", "    "))},
			{"JSON, tabs", edit.FormatJSON, []byte(strings.ReplaceAll(settings, "  ", "\t"))},
			{"JSON, CRLF", edit.FormatJSON, []byte(crlf)},
			{"JSON, no final newline", edit.FormatJSON, []byte(strings.TrimSuffix(settings, "\n"))},
			{"JSON, CRLF and no final newline", edit.FormatJSON, []byte(strings.TrimSuffix(crlf, "\r\n"))},
			{"JSON, on one line", edit.FormatJSON, []byte(`{"model":"opus"}`)},
			{"JSON, an empty object", edit.FormatJSON, []byte("{}\n")},
			{"JSON, an empty file", edit.FormatJSON, []byte{}},
			{"JSON, a byte order mark", edit.FormatJSON, append([]byte{0xEF, 0xBB, 0xBF}, settings...)},
			{"JSONC, comments and trailing commas", edit.FormatJSONC, []byte("{\n  // which model\n  \"model\": \"opus\", /* the big one */\n  \"list\": [1, 2,],\n}\n")},
			{"JSON, an empty hooks object", edit.FormatJSON, []byte("{\n  \"hooks\": {},\n  \"model\": \"opus\"\n}\n")},
			{"JSON, an empty hooks object over two lines", edit.FormatJSON, []byte("{\n  \"hooks\": {\n  }\n}\n")},
			{"JSON, an empty Stop list", edit.FormatJSON, []byte("{\n  \"hooks\": {\n    \"Stop\": [ ]\n  }\n}\n")},
			{"JSON, no file", edit.FormatJSON, nil},
			{"TOML, ending with a newline", edit.FormatTOML, []byte("model = \"o\"\n")},
			{"TOML, ending without a newline", edit.FormatTOML, []byte("model = \"o\"")},
			{"TOML, CRLF", edit.FormatTOML, []byte("model = \"o\"\r\n[ui]\r\ntheme = \"dark\"\r\n")},
			{"TOML, an empty file", edit.FormatTOML, []byte{}},
			{"TOML, no file", edit.FormatTOML, nil},
			{"YAML", edit.FormatYAML, []byte("model: o\ndark-mode: true\n")},
			{"a script with a shebang", edit.FormatScript, []byte("#!/bin/sh\necho done\n")},
			{"a script, no file", edit.FormatScript, nil},
			{"an own file", edit.FormatOwn, nil},
		} {
			roundTrip(t, f, nil)
		}
	})

	t.Run("SPEC-Setup-001-AC-04 an empty hooks object of the user's is kept", func(t *testing.T) {
		f := file{"an empty hooks object", edit.FormatJSON, []byte("{\n  \"hooks\": {},\n  \"model\": \"opus\"\n}\n")}
		const want = `{
  "hooks": {
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "agentbell notify --agent fake --event done"
          }
        ]
      }
    ]
  },
  "model": "opus"
}
`
		roundTrip(t, f, func(with []byte) {
			if string(with) != want {
				t.Errorf("with the Hook the file holds:\n%s\nwant:\n%s", with, want)
			}
		})
	})

	t.Run("SPEC-Setup-001-AC-05 the user's own hooks, keys and comments stay as they are", func(t *testing.T) {
		for _, tc := range []struct {
			file
			want string
		}{
			{file{"JSONC with the user's Stop hook", edit.FormatJSONC, []byte(`{
  // my settings
  "hooks": {
    "Stop": [
      { "hooks": [ { "type": "command", "command": "say done" } ] } // mine
    ]
  },
  "env": { "API_KEY": "secret" }, /* keep */
}
`)}, `{
  // my settings
  "hooks": {
    "Stop": [
      { "hooks": [ { "type": "command", "command": "say done" } ] }, // mine
      {
        "hooks": [
          {
            "type": "command",
            "command": "agentbell notify --agent fake --event done"
          }
        ]
      }
    ]
  },
  "env": { "API_KEY": "secret" }, /* keep */
}
`},
			{file{"JSON with the user's hooks for another Event", edit.FormatJSON, []byte(`{
    "hooks": {
        "PreToolUse": [
            {"matcher": "Bash", "hooks": [{"type": "command", "command": "check"}]}
        ]
    },
    "model": "opus"
}`)}, `{
    "hooks": {
        "PreToolUse": [
            {"matcher": "Bash", "hooks": [{"type": "command", "command": "check"}]}
        ],
        "Stop": [
            {
                "hooks": [
                    {
                        "type": "command",
                        "command": "agentbell notify --agent fake --event done"
                    }
                ]
            }
        ]
    },
    "model": "opus"
}`},
			{file{"TOML with the user's hooks", edit.FormatTOML, []byte("# mine\n[[hooks]]\nevent = \"Stop\"\ncommand = \"say done\" # keep\n")},
				"# mine\n[[hooks]]\nevent = \"Stop\"\ncommand = \"say done\" # keep\n\n# >>> agentbell >>>\n" + fakeTOML + "# <<< agentbell <<<\n"},
			{file{"a script with the user's lines", edit.FormatScript, []byte("#!/bin/sh\n# mine\necho done\n")},
				"#!/bin/sh\n\n# >>> agentbell >>>\n" + fakeLine + "# <<< agentbell <<<\n# mine\necho done\n"},
		} {
			roundTrip(t, tc.file, func(with []byte) {
				if string(with) != tc.want {
					t.Errorf("%s: with the Hook the file holds:\n%s\nwant:\n%s", tc.name, with, tc.want)
				}
			})
		}
	})
}

// SPDX-License-Identifier: MIT

package edit_test

import (
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/setup/edit"
)

func TestBlock(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-43 a block that would break the file is a conflict, and a script's block keeps the shebang first", func(t *testing.T) {
		for _, tc := range []struct {
			name, before, body string
			check              func([]byte) error
		}{
			{"TOML with an inline hooks list", "hooks = []\n", fakeTOML, edit.CheckTOML},
			{"YAML that sets notifications-command already", "notifications-command: say done\n", fakeYAML, edit.CheckYAML},
			{"YAML that would get a key twice", "model: o\nnotifications-command: \"\"\ndark-mode: true\n", fakeYAML, edit.CheckYAML},
		} {
			out, err := edit.SetBlock([]byte(tc.before), tc.body, edit.BlockAtEnd, tc.check)
			if codeOf(err) != edit.CodeConflict || out != nil {
				t.Errorf("%s: SetBlock returned %q, %v; want nothing and E_CONFLICT", tc.name, out, err)
			}
			if err != nil && (strings.Contains(err.Error(), "say done") || strings.Contains(err.Error(), "model")) {
				t.Errorf("%s: the error quotes the file: %v", tc.name, err)
			}
		}

		for _, tc := range []struct {
			name, before, want string
		}{
			{"a script with a shebang", "#!/bin/sh\necho done\n",
				"#!/bin/sh\n\n# >>> agentbell >>>\n" + fakeLine + "# <<< agentbell <<<\necho done\n"},
			{"a script without a shebang: the block goes first", "echo done\nexit 0\n",
				"# >>> agentbell >>>\n" + fakeLine + "# <<< agentbell <<<\necho done\nexit 0\n"},
			{"a script that is its shebang alone, without a line break", "#!/bin/sh",
				"#!/bin/sh\n# >>> agentbell >>>\n" + fakeLine + "# <<< agentbell <<<\n"},
			{"a script with CRLF", "#!/bin/sh\r\necho done\r\n",
				"#!/bin/sh\r\n\r\n# >>> agentbell >>>\r\nagentbell notify --agent fake --event done\r\n# <<< agentbell <<<\r\necho done\r\n"},
			{"an empty file", "", "# >>> agentbell >>>\n" + fakeLine + "# <<< agentbell <<<\n"},
			{"a file that is one line break", "\n", "# >>> agentbell >>>\n" + fakeLine + "# <<< agentbell <<<\n\n"},
		} {
			out, err := edit.SetBlock([]byte(tc.before), fakeLine, edit.BlockAfterFirstLine, nil)
			if err != nil || string(out) != tc.want {
				t.Errorf("%s: SetBlock returned\n%q, %v\nwant\n%q", tc.name, out, err, tc.want)
			}
			if body, ok := edit.HasBlock(out); !ok || body != fakeLine {
				t.Errorf("%s: HasBlock found %q, %v; want the block's line", tc.name, body, ok)
			}
			if back := edit.RemoveBlock(out); string(back) != tc.before {
				t.Errorf("%s: RemoveBlock returned %q; want the file as it was, %q", tc.name, back, tc.before)
			}
		}

		// A file without a block is left alone.
		if out := edit.RemoveBlock([]byte("echo done\n")); string(out) != "echo done\n" {
			t.Errorf("RemoveBlock on a file without a block returned %q; want it unchanged", out)
		}
		if _, ok := edit.HasBlock([]byte("echo '# >>> agentbell >>>'\n")); ok {
			t.Error("HasBlock took a line that only quotes the marker for a block")
		}
	})

	t.Run("SPEC-Setup-001-AC-44 a block that is there is replaced, never doubled", func(t *testing.T) {
		const before = "#!/bin/sh\n# mine\n"
		first, err := edit.SetBlock([]byte(before), fakeLine, edit.BlockAfterFirstLine, nil)
		if err != nil {
			t.Fatal(err)
		}
		const newer = "'/opt/agent bell/agentbell' notify --agent fake --event done\n"
		second, err := edit.SetBlock(first, newer, edit.BlockAtEnd, nil)
		const want = "#!/bin/sh\n\n# >>> agentbell >>>\n" + newer + "# <<< agentbell <<<\n# mine\n"
		if err != nil || string(second) != want {
			t.Errorf("the second SetBlock returned\n%q, %v\nwant the block replaced where it is:\n%q", second, err, want)
		}
		if n := strings.Count(string(second), "# >>> agentbell >>>") + strings.Count(string(second), "# <<< agentbell <<<"); n != 2 {
			t.Errorf("the file has %d marker lines; want one pair", n)
		}
		// The same block again changes nothing.
		if third, err := edit.SetBlock(second, newer, edit.BlockAfterFirstLine, nil); err != nil || string(third) != want {
			t.Errorf("the same block again returned %q, %v; want no change", third, err)
		}
		if back := edit.RemoveBlock(second); string(back) != before {
			t.Errorf("RemoveBlock returned %q; want %q", back, before)
		}

		// Lines another program wrote into the block can be kept after it: they outlive its update
		// and its removal.
		const record = "[hooks.state.\"k\"]\ntrusted_hash = \"h\"\n"
		for _, tc := range []struct{ name, in, want string }{
			{"LF", "a = 1\n\n# >>> agentbell >>>\nx = 1\n# <<< agentbell <<<\nb = 2\n",
				"a = 1\n\n# >>> agentbell >>>\nx = 1\n# <<< agentbell <<<\n" + record + "b = 2\n"},
			{"CRLF", "a = 1\r\n\r\n# >>> agentbell >>>\r\nx = 1\r\n# <<< agentbell <<<\r\n",
				"a = 1\r\n\r\n# >>> agentbell >>>\r\nx = 1\r\n# <<< agentbell <<<\r\n[hooks.state.\"k\"]\r\ntrusted_hash = \"h\"\r\n"},
			{"an end line without a line break", "# >>> agentbell >>>\nx = 1\n# <<< agentbell <<<",
				"# >>> agentbell >>>\nx = 1\n# <<< agentbell <<<\n" + record},
			{"no block", "a = 1\n", "a = 1\n"},
		} {
			if got := string(edit.AfterBlock([]byte(tc.in), record)); got != tc.want {
				t.Errorf("AfterBlock, %s: got %q; want %q", tc.name, got, tc.want)
			}
		}
		if got := string(edit.RemoveBlock(edit.AfterBlock([]byte("a = 1\n\n# >>> agentbell >>>\nx = 1\n# <<< agentbell <<<\n"), record))); got != "a = 1\n"+record {
			t.Errorf("RemoveBlock after AfterBlock left %q; want the lines kept", got)
		}
		// A file without a final line break keeps the one before the block when lines follow it:
		// they never join its last line.
		ended, err := edit.SetBlock([]byte("a = 1"), "x = 1\n", edit.BlockAtEnd, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := string(edit.RemoveBlock(edit.AfterBlock(ended, record))); got != "a = 1\n"+record {
			t.Errorf("RemoveBlock with lines after a block that ended a file without a final line break left %q; want %q", got, "a = 1\n"+record)
		}
		if got := string(edit.RemoveBlock(ended)); got != "a = 1" {
			t.Errorf("RemoveBlock of a block that ends the file left %q; want the file as it was", got)
		}

		// A block whose end line is gone is not guessed at.
		broken := strings.Replace(string(first), "# <<< agentbell <<<\n", "", 1)
		if out, err := edit.SetBlock([]byte(broken), fakeLine, edit.BlockAtEnd, nil); codeOf(err) != edit.CodeConflict || out != nil {
			t.Errorf("SetBlock on a block without its end line returned %q, %v; want E_CONFLICT", out, err)
		}
		if out := edit.RemoveBlock([]byte(broken)); string(out) != broken {
			t.Errorf("RemoveBlock on a block without its end line changed the file to %q", out)
		}
	})

	t.Run("SPEC-Setup-001-AC-44 an entry that is there is replaced, never doubled", func(t *testing.T) {
		const before = "{\n  \"Stop\": [\n    {\"command\": \"say done\"}\n  ]\n}\n"
		doc, err := edit.OpenJSON([]byte(before), edit.FormatJSON)
		if err != nil {
			t.Fatal(err)
		}
		isOurs := func(elem []byte) bool { return strings.Contains(string(elem), "notify --agent fake") }
		for _, entry := range []string{
			`{"command":"/old/agentbell notify --agent fake"}`,
			`{"command":"/new/agentbell notify --agent fake"}`,
		} {
			// As an Integration updates its Hook: the old entry out, the new one in.
			if _, err := doc.RemoveWhere("/Stop", isOurs, []byte(before)); err != nil {
				t.Fatal(err)
			}
			if err := doc.Append("/Stop", []byte(entry)); err != nil {
				t.Fatal(err)
			}
		}
		const want = "{\n  \"Stop\": [\n    {\"command\": \"say done\"},\n    {\n      \"command\": \"/new/agentbell notify --agent fake\"\n    }\n  ]\n}\n"
		if got := string(doc.Bytes()); got != want {
			t.Errorf("after the update the file is\n%q\nwant\n%q", got, want)
		}
	})
}

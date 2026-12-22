// SPDX-License-Identifier: MIT

package integrations_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/integrations"
	"github.com/astro05/AgentBell/internal/setup"
)

// The Forms table of §3.1, by Agent: how each Form's name starts, and what its vendor documents.
var formsTable = map[string][]struct {
	name  string
	hooks setup.FormHooks
}{
	"claude-code": {
		{"Claude desktop app, Code tab", setup.FormHooksYes},
		{"VS Code extension", setup.FormHooksYes},
		{"JetBrains plugin", setup.FormHooksYes},
		{"Claude desktop app: Cowork and chat", setup.FormNone},
		{"Cloud, SSH and WSL sessions", setup.FormNone},
	},
	"codex": {
		{"Codex in the ChatGPT desktop app", setup.FormHooksYes},
		{"IDE extension", setup.FormUnconfirmed},
		{"Cloud tasks", setup.FormNone},
	},
	"gemini-cli": {
		{"IDE companion", setup.FormHooksYes},
		{"gemini --acp", setup.FormUnconfirmed},
	},
	"antigravity-cli": {{"Antigravity App and Antigravity IDE", setup.FormUnconfirmed}},
	"copilot-cli": {
		{"Copilot in VS Code", setup.FormHooksYes},
		{"GitHub Copilot app", setup.FormUnconfirmed},
		{"Copilot in JetBrains and Visual Studio", setup.FormNone},
	},
	"opencode": {
		{"OpenCode Desktop", setup.FormHooksYes},
		{"Zed (ACP)", setup.FormUnconfirmed},
	},
	"grok-build": {
		{"Grok Build desktop app (formerly Cursor)", setup.FormHooksYes},
		{"Cloud agents", setup.FormNone},
		{"cursor-agent acp", setup.FormNone},
	},
	"qwen-code": {{"Qwen Code desktop app", setup.FormUnconfirmed}},
	"kimi-code": {
		{"Kimi Code Desktop", setup.FormHooksYes},
		{"VS Code extension", setup.FormUnconfirmed},
	},
	"auggie": {
		{"Augment for VS Code and IntelliJ", setup.FormHooksYes},
		{"auggie --acp", setup.FormUnconfirmed},
	},
	"devin": {
		{"Devin Desktop", setup.FormHooksYes},
		{"devin acp", setup.FormUnconfirmed},
	},
	"kiro": {
		{"Kiro IDE", setup.FormHooksYes},
		{"kiro-cli acp", setup.FormHooksYes},
	},
	"vibe": {{"VS Code extension, vibe-acp", setup.FormUnconfirmed}},
	"cline": {
		{"VS Code extension", setup.FormHooksYes},
		{"JetBrains plugin, cline --acp", setup.FormUnconfirmed},
	},
	"amp": {{"Amp apps", setup.FormNone}},
}

func TestForms(t *testing.T) {
	t.Run("SPEC-Integrations-001-AC-62 every Agent names its app and IDE Forms, and what its vendor documents", func(t *testing.T) {
		for _, in := range integrations.All() {
			id := in.AgentID()
			var got []setup.Form
			if lister, ok := in.(setup.FormLister); ok {
				got = lister.Forms()
			}
			want := formsTable[id]
			if len(got) != len(want) {
				t.Errorf("%s: %d Forms; want %d: %+v", id, len(got), len(want), got)
				continue
			}
			for i, f := range got {
				if !strings.HasPrefix(f.Name, want[i].name) || f.Hooks != want[i].hooks {
					t.Errorf("%s: Form %d is %q, %s; want %q…, %s", id, i+1, f.Name, f.Hooks, want[i].name, want[i].hooks)
				}
				if f.Hooks != setup.FormHooksYes && f.Note == "" {
					t.Errorf("%s: %q is %s without saying why", id, f.Name, f.Hooks)
				}
				if f.Note != "" && (!strings.HasSuffix(f.Note, ".") || strings.ContainsAny(f.Note, "\r\n")) {
					t.Errorf("%s: the note %q of %q isn't one sentence line", id, f.Note, f.Name)
				}
				if strings.ContainsAny(f.Name, "\r\n") || strings.HasSuffix(f.Name, ".") {
					t.Errorf("%s: the Form name %q", id, f.Name)
				}
			}
		}
		for _, id := range []string{"aider", "roo-code", "zed"} {
			if len(formsTable[id]) != 0 {
				t.Errorf("%s has Forms in the table", id)
			}
		}
	})

	t.Run("SPEC-Integrations-001-AC-63 an Agent the user has only as an app is detected by its hook file's folder", func(t *testing.T) {
		// The folder that holds each Agent's hook file, which its app Form makes too.
		folders := map[string]string{
			"claude-code": ".claude",
			"codex":       ".codex",
			"copilot-cli": ".copilot",
			"opencode":    ".config/opencode",
			"grok-build":  ".cursor",
			"kimi-code":   ".kimi-code",
			"auggie":      ".augment",
			"devin":       ".config/devin",
			"kiro":        ".kiro",
			"cline":       "Documents/Cline",
		}
		for _, in := range integrations.All() {
			id := in.AgentID()
			lister, ok := in.(setup.FormLister)
			if !ok {
				continue
			}
			app := false
			for _, f := range lister.Forms() {
				app = app || f.Hooks == setup.FormHooksYes
			}
			folder, known := folders[id]
			if id == "gemini-cli" {
				continue // its Form is the CLI itself, in the IDE's terminal
			}
			if app != known {
				t.Errorf("%s: a Form with hooks: %v; a folder to detect it by: %v", id, app, known)
				continue
			}
			if !app {
				continue
			}
			home := t.TempDir()
			put(t, home, map[string][]byte{folder + "/keep": nil})
			sys := system(home, nil) // nothing on PATH
			ran := false
			sys.Version = func(context.Context, []string) string { ran = true; return "" }
			found := in.Detect(context.Background(), sys)
			if !found.Installed || !strings.Contains(filepath.ToSlash(found.Evidence), folder) || ran {
				t.Errorf("%s with only ~/%s: Detect = %+v, a program run: %v; want installed by that folder", id, folder, found, ran)
			}
		}
	})
}

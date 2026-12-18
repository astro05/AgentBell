// SPDX-License-Identifier: MIT

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeFocusPrograms puts wezterm and open on a PATH of their own: each records its arguments, a
// line each, and succeeds.
func fakeFocusPrograms(t *testing.T, environ []string) (env []string, record string) {
	t.Helper()
	dir := t.TempDir()
	record = filepath.Join(dir, "record")
	for _, name := range []string{"wezterm", "open"} {
		file, script := filepath.Join(dir, name), "#!/bin/sh\necho \"$@\" >>\"$FAKE_RECORD\"\n"
		if runtime.GOOS == "windows" {
			file, script = file+".bat", "@>>\"%FAKE_RECORD%\" echo %*\r\n" // the redirect first: "7>>" would be a stream number
		}
		if err := os.WriteFile(file, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	path := dir
	for _, kv := range environ {
		if name, value, _ := strings.Cut(kv, "="); strings.EqualFold(name, "PATH") {
			path += string(os.PathListSeparator) + value
		}
	}
	return with(environ, map[string]string{"PATH": path, "FAKE_RECORD": record}), record
}

func TestGo(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-17 go brings a Session forward by its key or its link, and names what is wrong", func(t *testing.T) {
		home := t.TempDir()
		environ, record := fakeFocusPrograms(t, isolatedEnv(home))
		_, state, _ := ownFiles(home)
		const key = "0123456789abcdef"
		writeFile(t, filepath.Join(state, "sessions", key+".json"), `{"schemaVersion":1,"key":"`+key+`",`+
			`"agent":"claude-code","agentName":"Claude Code","event":"waiting",`+
			`"since":"2026-12-18T13:00:00.000Z","updated":"2026-12-18T13:00:00.000Z",`+
			`"project":"shop","place":"3fa9c2e1","terminal":"WezTerm","folder":"",`+
			`"focus":{"tty":"","ids":{"WEZTERM_PANE":"7"}}}`)

		var report struct {
			SchemaVersion  int
			Session, Level string
			Method         string
		}
		r := runIn(t, environ, agentbell, "go", key, "--json")
		if err := json.Unmarshal([]byte(r.stdout), &report); err != nil || r.code != 0 {
			t.Fatalf("go --json: exit %d, %q, %q: %v", r.code, r.stdout, r.stderr, err)
		}
		if report.SchemaVersion != 1 || report.Session != key || report.Level != "pane" || report.Method != "wezterm-cli" {
			t.Errorf("go --json = %+v", report)
		}
		if !strings.HasPrefix(r.stdout, `{"schemaVersion":1,"session":"`+key+`","level":"pane","method":"wezterm-cli"}`) {
			t.Errorf("go --json field order: %q", r.stdout)
		}

		if r := runIn(t, environ, agentbell, "go", "agentbell:go?session="+key); r.code != 0 || !strings.Contains(r.stdout, "Claude Code · shop") {
			t.Errorf("go <link>: exit %d, %q, %q", r.code, r.stdout, r.stderr)
		}
		b, _ := os.ReadFile(record)
		if got := strings.Count(string(b), "cli activate-pane --pane-id 7"); got != 2 {
			t.Errorf("wezterm ran %d times with the pane: %q", got, b)
		}

		if r := runIn(t, environ, agentbell, "go", "agentbell:go?session=ZZZ"); r.code != 2 || !strings.Contains(r.stderr, "(E_USAGE)") {
			t.Errorf("go <bad link>: exit %d, %q; want E_USAGE, exit 2", r.code, r.stderr)
		}
		if r := runIn(t, environ, agentbell, "go", "fedcba9876543210"); r.code != 1 || !strings.Contains(r.stderr, "(E_SESSION_NOT_FOUND)") {
			t.Errorf("go <no file>: exit %d, %q; want E_SESSION_NOT_FOUND, exit 1", r.code, r.stderr)
		}
	})
}

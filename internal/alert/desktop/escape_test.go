// SPDX-License-Identifier: MIT

package desktop_test

import (
	"encoding/base64"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/astro05/AgentBell/internal/alert/desktop"
)

// decodeCommand turns the value of PowerShell's -EncodedCommand back into the script: base64 of
// UTF-16, low byte first.
func decodeCommand(t *testing.T, encoded string) string {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(b)%2 != 0 {
		t.Fatalf("-EncodedCommand is not base64 of UTF-16 text: %v", err)
	}
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(units))
}

func TestTextIsData(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-29 notification text reaches each notifier as data, never as a command", func(t *testing.T) {
		pwned := filepath.Join(t.TempDir(), "pwned")
		hostile := `'single' "double" ` + "`backtick` $(touch " + pwned + ") <b>& ]]> ; rm -rf ~ | %PATH% \\"
		n := desktop.Notification{Key: "codex", Title: "Title " + hostile, Body: "Body " + hostile + "\nsecond line"}
		b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

		// macOS: the script is fixed, and the text is two arguments of it.
		mac := fakePrograms(t, "osascript=ok")
		got := selected(t, "darwin", nil, mac.lookPath)
		if len(got) != 1 {
			t.Fatalf("macOS: selected %q; want [osascript]", names(got))
		}
		if err := got[0].Show(t.Context(), n); err != nil {
			t.Fatal(err)
		}
		wantMac := []string{"-e", "on run argv", "-e", "display notification (item 2 of argv) with title (item 1 of argv)", "-e", "end run", n.Title, n.Body}
		if runs := mac.runs(t); len(runs) != 1 || !slices.Equal(runs[0], wantMac) {
			t.Errorf("osascript ran as %q; want once, as %q", runs, wantMac)
		}

		// Linux: two arguments after "--", so that a text starting with "-" is no option.
		linux := fakePrograms(t, "notify-send=ok")
		got = selected(t, "linux", nil, linux.lookPath)
		if len(got) != 1 {
			t.Fatalf("Linux: selected %q; want [notify-send]", names(got))
		}
		dashed := desktop.Notification{Key: "codex", Title: "--help", Body: n.Body}
		for _, each := range []desktop.Notification{n, dashed} {
			if err := got[0].Show(t.Context(), each); err != nil {
				t.Fatal(err)
			}
		}
		// The body is markup to the notification service, as on D-Bus: its three characters are escaped.
		wantLinux := [][]string{{"--app-name=AgentBell", "--", n.Title, desktop.Markup(n.Body)}, {"--app-name=AgentBell", "--", "--help", desktop.Markup(n.Body)}}
		if runs := linux.runs(t); !slices.EqualFunc(runs, wantLinux, slices.Equal[[]string]) {
			t.Errorf("notify-send ran as %q; want %q", runs, wantLinux)
		}

		// Windows PowerShell: a fixed script that holds the text only as base64.
		windows := fakePrograms(t, `System32\WindowsPowerShell\v1.0\powershell.exe=ok`)
		got = selected(t, "windows", map[string]string{"SystemRoot": windows.dir}, noPrograms)
		if len(got) != 2 || got[1].Name() != "PowerShell" {
			t.Fatalf("Windows: selected %q; want [toast PowerShell]", names(got))
		}
		if err := got[1].Show(t.Context(), n); err != nil {
			t.Fatal(err)
		}
		runs := windows.runs(t)
		if len(runs) != 1 || len(runs[0]) != 4 || !slices.Equal(runs[0][:3], []string{"-NoProfile", "-NonInteractive", "-EncodedCommand"}) {
			t.Fatalf("PowerShell ran as %q; want once, as -NoProfile -NonInteractive -EncodedCommand <base64>", runs)
		}
		script := decodeCommand(t, runs[0][3])
		for _, part := range []string{"'" + b64(n.Title) + "'", "'" + b64(n.Body) + "'", "'" + b64(n.Key) + "'"} {
			if strings.Count(script, part) != 1 {
				t.Errorf("the script holds %s %d times; want once\n%s", part, strings.Count(script, part), script)
			}
			script = strings.Replace(script, part, "''", 1)
		}
		// With the three values taken out, nothing of this notification is left in the script.
		if err := got[1].Show(t.Context(), desktop.Notification{}); err != nil {
			t.Fatal(err)
		}
		if runs = windows.runs(t); len(runs) != 2 || decodeCommand(t, runs[1][3]) != script {
			t.Errorf("the script changes with the text in more than its three base64 values:\n%s", script)
		}
		for _, text := range []string{"pwned", "backtick", "codex", "Title", "second line"} {
			if strings.Contains(script, text) {
				t.Errorf("the script holds %q as plain text\n%s", text, script)
			}
		}

		// D-Bus: the body is markup, where three characters have a meaning.
		if got, want := desktop.Markup("a <b>&</b> ]]> 'q' \"d\""), "a &lt;b&gt;&amp;&lt;/b&gt; ]]&gt; 'q' \"d\""; got != want {
			t.Errorf("the D-Bus body is %q; want %q", got, want)
		}

		if _, err := os.Stat(pwned); err == nil {
			t.Errorf("%s exists: a notifier ran the text as a command", pwned)
		}
	})
}

func TestPowerShellTag(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-46 the toast's tag is the replacement key, in AgentBell's group", func(t *testing.T) {
		windows := fakePrograms(t, `System32\WindowsPowerShell\v1.0\powershell.exe=ok`)
		got := selected(t, "windows", map[string]string{"SystemRoot": windows.dir}, noPrograms)
		if len(got) != 2 || got[1].Name() != "PowerShell" {
			t.Fatalf("Windows: selected %q; want [toast PowerShell]", names(got))
		}
		if err := got[1].Show(t.Context(), desktop.Notification{Key: "a-11111111", Title: "A \u00b7 alpha: finished", Body: "x"}); err != nil {
			t.Fatal(err)
		}
		runs := windows.runs(t)
		if len(runs) != 1 || len(runs[0]) != 4 {
			t.Fatalf("PowerShell ran as %q; want once, with -EncodedCommand", runs)
		}
		script := decodeCommand(t, runs[0][3])
		tag := "$tag = Text '" + base64.StdEncoding.EncodeToString([]byte("a-11111111")) + "'"
		if !strings.Contains(script, tag) || !strings.Contains(script, "$toast.Tag = $tag") || !strings.Contains(script, "$toast.Group = 'agentbell'") {
			t.Errorf("the script doesn't set tag a-11111111 in group agentbell:\n%s", script)
		}
	})
}

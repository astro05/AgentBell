// SPDX-License-Identifier: MIT

package sound

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"regexp"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestHostPlayer(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-36 in WSL the host's PowerShell plays the Windows path, given as base64", func(t *testing.T) {
		cached := "/home/José Núñez/.cache/agentbell/sounds/chime-0123abcd.wav"
		windows := `\\wsl.localhost\Ubuntu\home\José Núñez\.cache\agentbell\sounds\chime-0123abcd.wav`
		var asked string
		p := hostPlayer{powershell: "powershell.exe", wslPath: func(_ context.Context, path string) (string, error) {
			asked = path
			return windows, nil
		}}

		argv, err := p.command(context.Background(), cached)
		if err != nil {
			t.Fatal(err)
		}
		if asked != cached {
			t.Errorf("wslpath was asked for %q; want %q", asked, cached)
		}
		if len(argv) != 5 || strings.Join(argv[:4], " ") != "powershell.exe -NoProfile -NonInteractive -EncodedCommand" {
			t.Fatalf("the command is %q; want powershell.exe -NoProfile -NonInteractive -EncodedCommand <b64>", argv)
		}
		raw, err := base64.StdEncoding.DecodeString(argv[4])
		if err != nil || len(raw)%2 != 0 {
			t.Fatalf("-EncodedCommand is not base64 of UTF-16 text: %v", err)
		}
		units := make([]uint16, len(raw)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(raw[2*i:])
		}
		script := string(utf16.Decode(units))

		if !strings.Contains(script, "Media.SoundPlayer") || !strings.Contains(script, ".PlaySync()") {
			t.Errorf("the script doesn't play with Media.SoundPlayer PlaySync():\n%s", script)
		}
		for _, part := range []string{"José", "Núñez", "wsl.localhost", "chime"} {
			if strings.Contains(script, part) {
				t.Errorf("the path's %q is in the script's source:\n%s", part, script)
			}
		}
		quoted := regexp.MustCompile(`FromBase64String\('([A-Za-z0-9+/=]+)'\)`).FindStringSubmatch(script)
		if quoted == nil {
			t.Fatalf("the script decodes no base64 path:\n%s", script)
		}
		if path, err := base64.StdEncoding.DecodeString(quoted[1]); err != nil || string(path) != windows {
			t.Errorf("the base64 in the script decodes to %q (%v); want the wslpath output %q", path, err, windows)
		}
	})
}

// SPDX-License-Identifier: MIT

package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMute(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-59 mute and unmute, by the clock of the test seam", func(t *testing.T) {
		m := newMachine(t, nil)
		m.environ = with(m.environ, map[string]string{"E2EFAKE_NOW": "2026-12-18T13:00:00Z", "E2EFAKE_TZ": "UTC"})
		api := filepath.Join(t.TempDir(), "api")
		if err := os.Mkdir(api, 0o700); err != nil {
			t.Fatal(err)
		}
		_, state, _ := ownFiles(m.home)
		mute := func() map[string]any {
			t.Helper()
			b, err := os.ReadFile(filepath.Join(state, "mute.json"))
			if err != nil {
				t.Fatal(err)
			}
			var v map[string]any
			if err := json.Unmarshal(b, &v); err != nil {
				t.Fatal(err)
			}
			return v
		}

		if r := m.run(t, "mute", "30m"); r.code != 0 || r.stdout != "✓ Alerts muted until 13:30.\n" {
			t.Errorf("mute 30m: exit %d, %q, %q", r.code, r.stdout, r.stderr)
		}
		r := m.run(t, "mute", "1h", "--project", api, "--json")
		var report struct {
			SchemaVersion  int
			Project, Place string
			Until          string
		}
		if err := json.Unmarshal([]byte(r.stdout), &report); err != nil || r.code != 0 {
			t.Fatalf("mute 1h --project --json: exit %d, %q: %v", r.code, r.stdout, err)
		}
		if report.SchemaVersion != 1 || report.Project != "api" || len(report.Place) != 8 || report.Until != "2026-12-18T14:00:00Z" {
			t.Errorf("mute --json = %+v", report)
		}
		if r := m.run(t, "mute", "tomorrow"); r.code != 0 || r.stdout != "✓ Alerts muted until tomorrow 08:00.\n" {
			t.Errorf("mute tomorrow: exit %d, %q, %q", r.code, r.stdout, r.stderr)
		}
		if got := mute()["until"]; got != "2026-12-19T08:00:00.000Z" {
			t.Errorf("until = %v; want tomorrow 08:00", got)
		}
		if r := m.run(t, "mute", "2h"); r.code != 2 || !strings.Contains(r.stderr, "(E_USAGE)") {
			t.Errorf("mute 2h: exit %d, %q; want E_USAGE, exit 2", r.code, r.stderr)
		}
		root := string(filepath.Separator)
		if vol := filepath.VolumeName(api); vol != "" {
			root = vol + root
		}
		if r := m.run(t, "mute", "1h", "--project", root); r.code != 2 || r.stderr != "agentbell: "+root+" is not a project folder (E_NO_PROJECT)\n" {
			t.Errorf("mute --project %s: exit %d, %q; want E_NO_PROJECT, exit 2", root, r.code, r.stderr)
		}

		// While muted, an Alert from the project is skipped, with no Tray running.
		cmd := exec.CommandContext(t.Context(), fakebell(t), "notify", "--agent", "fake", "--event", "done")
		cmd.Dir, cmd.Env = api, m.environ
		cmd.Stdin = bytes.NewReader(nil)
		if out, err := cmd.CombinedOutput(); err != nil || len(out) != 0 {
			t.Errorf("notify: %v, %q", err, out)
		}
		if got := records(m.home, "notify"); len(got) != 1 || !strings.Contains(got[0], " outcome=skipped-muted ") {
			t.Errorf("notify records = %q; want one skipped-muted", got)
		}

		if r := m.run(t, "unmute", "--project", api); r.code != 0 || r.stdout != "✓ Alerts of api unmuted.\n" {
			t.Errorf("unmute --project: exit %d, %q, %q", r.code, r.stdout, r.stderr)
		}
		if v := mute(); v["until"] != "2026-12-19T08:00:00.000Z" || len(v["projects"].([]any)) != 0 {
			t.Errorf("after unmute --project: %v; want the Mute of everything only", v)
		}
		if r := m.run(t, "unmute"); r.code != 0 || r.stdout != "✓ Alerts unmuted.\n" {
			t.Errorf("unmute: exit %d, %q, %q", r.code, r.stdout, r.stderr)
		}
		if v := mute(); v["until"] != "" || len(v["projects"].([]any)) != 0 {
			t.Errorf("after unmute: %v; want no Mute", v)
		}

		// mute.json can't be replaced: a folder stands where it should be.
		path := filepath.Join(state, "mute.json")
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if r := m.run(t, "mute", "30m"); r.code != 1 || !strings.Contains(r.stderr, "(E_MUTE_WRITE)") {
			t.Errorf("mute with mute.json unwritable: exit %d, %q; want E_MUTE_WRITE, exit 1", r.code, r.stderr)
		}
	})
}

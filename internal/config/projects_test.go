// SPDX-License-Identifier: MIT

package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestProjects(t *testing.T) {
	t.Run("SPEC-001-AC-58 Load reads the Project Sounds and drops the ones it can't use", func(t *testing.T) {
		base := t.TempDir()
		api, web := filepath.Join(base, "api"), filepath.Join(base, "web")
		q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
		text := `{
  "projects": [
    {"folder": "relative/api", "sound": "bell"},
    {"folder": ` + q(web) + `, "sound": "song.mp3"},
    7,
    {"folder": ` + q(api) + `, "sound": "bell"},
    {"folder": ` + q(web) + `, "sound": "chime"},
    {"folder": ` + q(api) + `, "sound": "chime"},
  ]
}`
		path := filepath.Join(base, "config.json")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		c, problems := Load(path)
		var keys []string
		for _, p := range problems {
			if p.Code != CodeValue {
				t.Errorf("problem %+v; want %s", p, CodeValue)
			}
			keys = append(keys, p.Key)
		}
		if want := []string{"projects[0]", "projects[1]", "projects[2]"}; !slices.Equal(keys, want) {
			t.Errorf("problems at %q; want %q", keys, want)
		}
		want := []ProjectSettings{{web, "chime"}, {api, "chime"}}
		if !slices.Equal(c.Projects, want) {
			t.Errorf("Projects = %v; want %v (in file order, the last entry of a folder counting)", c.Projects, want)
		}
		if ref, ok := c.ProjectSound(api); !ok || ref != "chime" {
			t.Errorf("ProjectSound(api) = %q, %v; want chime", ref, ok)
		}
	})

	t.Run("SPEC-001-AC-60 ProjectSound matches whole path elements, the longest folder winning", func(t *testing.T) {
		sep := string(filepath.Separator)
		root := filepath.VolumeName(t.TempDir()) + sep
		w := root + "w"
		api, web := filepath.Join(w, "api"), filepath.Join(w, "api", "web")
		c := Config{Projects: []ProjectSettings{{api, "bell"}, {web, "chime"}}}
		for _, tc := range []struct {
			goos, folder string
			want         SoundRef
		}{
			{runtime.GOOS, filepath.Join(web, "x"), "chime"},
			{runtime.GOOS, api, "bell"},
			{runtime.GOOS, filepath.Join(w, "apiary"), ""},
			{runtime.GOOS, w, ""},
			{"linux", filepath.Join(w, "API"), ""},
			{"darwin", filepath.Join(w, "API"), "bell"},
			{"windows", filepath.Join(w, "API", "src"), "bell"},
		} {
			got, ok := c.projectSound(tc.goos, tc.folder)
			if got != tc.want || ok != (tc.want != "") {
				t.Errorf("%s: projectSound(%s) = %q, %v; want %q", tc.goos, tc.folder, got, ok, tc.want)
			}
		}
		if runtime.GOOS == "windows" {
			c := Config{Projects: []ProjectSettings{{`C:\Work\API`, "bell"}}}
			if ref, ok := c.ProjectSound(`c:\work\api\src`); !ok || ref != "bell" {
				t.Errorf(`ProjectSound(c:\work\api\src) = %q, %v; want bell (EC-26)`, ref, ok)
			}
		}
	})
}

// SPDX-License-Identifier: MIT

package desktop_test

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/alert/desktop"
)

func TestOrigin(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-45 the project is the folder's last element, cleaned and cut; the place a hash of the path", func(t *testing.T) {
		// placeOf is the place as §3.1 states it: 8 lower-case hex characters of the SHA-256 of
		// the cleaned path.
		placeOf := func(folder string) string {
			sum := sha256.Sum256([]byte(filepath.Clean(folder)))
			return hex.EncodeToString(sum[:])[:8]
		}
		long := strings.Repeat("é", 60)
		type tc struct{ folder, project string }
		cases := []tc{
			{"/w/AgentBellKB", "AgentBellKB"},
			{"/w/Line1\nLine2\u202Eevil", "Line1 Line2evil"},
			{"/w/" + long, strings.Repeat("é", 40) + "…"},
			{"/w/AgentBellKB/", "AgentBellKB"},
			{"/w/   ", ""},
			{"/", ""},
		}
		if runtime.GOOS == "windows" {
			cases = append(cases,
				tc{`C:\w\My App`, "My App"},
				tc{`C:\`, ""},
				tc{`\\server\share`, ""},
			)
		}
		for _, c := range cases {
			folder := c.folder
			if runtime.GOOS == "windows" && strings.HasPrefix(folder, "/") {
				folder = `C:` + filepath.FromSlash(folder) // an absolute path on this OS
			}
			if got := desktop.Project(folder); got != c.project {
				t.Errorf("Project(%q) = %q; want %q", folder, got, c.project)
			}
			want := ""
			if c.project != "" {
				want = placeOf(folder)
			}
			if got := desktop.Place(folder); got != want {
				t.Errorf("Place(%q) = %q; want %q", folder, got, want)
			}
		}
	})
}

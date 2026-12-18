// SPDX-License-Identifier: MIT

package releasecheck

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// purego is the one module the Tray adds, for macOS only (REQ-Tray-001 plan D16; DEC-003).
const purego = "github.com/ebitengine/purego"

// previousModules are the modules of testdata/modules-v1.1.0.txt.
func previousModules(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("testdata/modules-v1.1.0.txt")
	if err != nil {
		t.Fatal(err)
	}
	var modules []string
	for _, line := range strings.Split(string(b), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			modules = append(modules, line)
		}
	}
	return modules
}

// newModules are the modules of deps that before doesn't hold.
func newModules(deps, before []string) []string {
	var added []string
	for _, d := range deps {
		if !slices.Contains(before, d) {
			added = append(added, d)
		}
	}
	return added
}

func TestModules(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-43 purego is in the darwin builds only, and no other module is new", func(t *testing.T) {
		before := previousModules(t)
		if added := newModules([]string{purego, "example.com/new"}, before); !slices.Equal(added, []string{purego, "example.com/new"}) {
			t.Fatalf("the check finds %q new; want purego and example.com/new", added)
		}
		dir := dist(t)
		for target, binary := range binaries(t, dir) {
			settings, deps := buildInfo(t, binary)
			if settings["CGO_ENABLED"] != "0" {
				t.Errorf("%s: CGO_ENABLED=%q; want 0", target, settings["CGO_ENABLED"])
			}
			want := []string(nil)
			if strings.HasPrefix(target, "darwin_") {
				want = []string{purego}
			}
			if added := newModules(deps, before); !slices.Equal(added, want) {
				t.Errorf("%s: modules not in v1.1.0: %q; want %q", target, added, want)
			}
		}
	})
}

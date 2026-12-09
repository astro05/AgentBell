// SPDX-License-Identifier: MIT

package releasecheck

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const rule = "================================================================================"

// noticeSections reads THIRD_PARTY_NOTICES.txt (tools/notices) as module name → licence text.
func noticeSections(notices string) map[string]string {
	sections := map[string]string{}
	parts := strings.Split(strings.ReplaceAll(notices, "\r\n", "\n"), "\n"+rule+"\n")
	for i := 1; i+1 < len(parts); i += 2 {
		head, text := parts[i], parts[i+1]
		name, _, _ := strings.Cut(head, " ")
		if !strings.Contains(head, "\nLicence: ") {
			continue
		}
		sections[name] = strings.TrimSpace(text)
	}
	return sections
}

// goLicenses makes sure go-licenses is on PATH: the release-check job installs it.
func goLicenses(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("go-licenses"); err != nil {
		t.Fatal("go-licenses is not on PATH: go install github.com/google/go-licenses/v2@v2.0.1")
	}
}

func TestNotices(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-03 the notices name every linked module with its licence; the check passes, and fails on GPL", func(t *testing.T) {
		dir := dist(t)
		var notices []byte
		for _, target := range targets {
			got := archiveFiles(t, filepath.Join(dir, archiveName(target)))["THIRD_PARTY_NOTICES.txt"]
			if notices == nil {
				notices = got
			} else if !bytes.Equal(got, notices) {
				t.Errorf("%s holds other notices than %s", archiveName(target), archiveName(targets[0]))
			}
		}
		sections := noticeSections(string(notices))
		if sections["Go"] == "" || !strings.Contains(sections["Go"], "The Go Authors") {
			t.Errorf("the notices lack Go's own licence")
		}
		for target, binary := range binaries(t, dir) {
			_, deps := buildInfo(t, binary)
			for _, dep := range deps {
				found := false
				for name, text := range sections {
					if (name == dep || strings.HasPrefix(name, dep+"/")) && text != "" {
						found = true
					}
				}
				if !found {
					t.Errorf("%s links %s, which the notices don't name with a licence text", target, dep)
				}
			}
		}

		goLicenses(t)
		root, err := filepath.Abs(filepath.Join("..", ".."))
		if err != nil {
			t.Fatal(err)
		}
		check := exec.Command("go", "run", "./tools/notices", "-out", "")
		check.Dir = root
		if out, err := check.CombinedOutput(); err != nil {
			t.Errorf("the licence check of agentbell: %v\n%s", err, out)
		}
		fixture := exec.Command("go", "run", "./tools/notices", "-dir", filepath.Join("tools", "releasecheck", "testdata", "gpl"), "-pkg", ".", "-out", "")
		fixture.Dir = root
		out, err := fixture.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "GPL") || !strings.Contains(string(out), "example.com/gpl") {
			t.Errorf("the licence check of a program with a GPL dependency: %v\n%s\nwant it to fail naming example.com/gpl's GPL", err, out)
		}
		if _, err := os.Stat(filepath.Join(root, "tools", "releasecheck", "testdata", "gpl", "THIRD_PARTY_NOTICES.txt")); err == nil {
			t.Error("the check-only run wrote notices for the fixture")
		}
	})
}

// SPDX-License-Identifier: MIT

package repocheck

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mitLicense is the MIT licence text (opensource.org/license/mit) with AgentBell's copyright line.
const mitLicense = `MIT License

Copyright (c) 2026 astro05

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
`

const spdxHeader = "// SPDX-License-Identifier: MIT"

func TestLicence(t *testing.T) {
	t.Run("SPEC-001-AC-39 LICENSE is MIT and every Go file carries the SPDX header", func(t *testing.T) {
		root := repoRoot(t)

		got, err := os.ReadFile(filepath.Join(root, "LICENSE"))
		if err != nil {
			t.Fatalf("LICENSE: %v", err)
		}
		if normalise(string(got)) != normalise(mitLicense) {
			t.Errorf("LICENSE is not the MIT licence with the line %q", "Copyright (c) 2026 astro05")
		}

		var missing []string
		err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if path != root && strings.HasPrefix(d.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if filepath.Ext(path) != ".go" {
				return nil
			}
			if first := firstLine(t, path); first != spdxHeader {
				rel, _ := filepath.Rel(root, path)
				missing = append(missing, rel)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(missing) > 0 {
			t.Errorf("first line is not %q in: %s", spdxHeader, strings.Join(missing, ", "))
		}
	})
}

func normalise(s string) string {
	return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
}

func firstLine(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	s.Scan()
	return strings.TrimSuffix(s.Text(), "\r")
}

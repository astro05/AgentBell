// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const (
	templateFile = "../../packaging/homebrew/agentbell.rb.tmpl"
	golden       = "../../packaging/homebrew/testdata/agentbell.rb"
)

func TestFormula(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-23 the formula of 1.2.3 equals the expected file, and Ruby accepts it", func(t *testing.T) {
		var out bytes.Buffer
		if err := run("1.2.3", "testdata/checksums.txt", templateFile, &out); err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(golden)
		if err != nil {
			t.Fatal(err)
		}
		if got := out.String(); got != strings.ReplaceAll(string(want), "\r\n", "\n") {
			t.Errorf("formula:\n%s\nwant (%s):\n%s", got, golden, want)
		}

		ruby, err := exec.LookPath("ruby")
		if err != nil {
			if os.Getenv("CI") != "" && runtime.GOOS != "windows" {
				t.Fatal("ruby is not installed; the macOS and Linux runners have it")
			}
			t.Skip("ruby is not installed here; CI checks the formula's syntax")
		}
		file := filepath.Join(t.TempDir(), "agentbell.rb")
		if err := os.WriteFile(file, out.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		if b, err := exec.Command(ruby, "-c", file).CombinedOutput(); err != nil {
			t.Errorf("ruby -c: %v\n%s", err, b)
		}
	})

	t.Run("a bad version, a missing archive or a bad checksums file is refused", func(t *testing.T) {
		dir := t.TempDir()
		partial := filepath.Join(dir, "partial.txt")
		if err := os.WriteFile(partial, []byte(strings.Repeat("a", 64)+"  agentbell_linux_amd64.tar.gz\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		bad := filepath.Join(dir, "bad.txt")
		if err := os.WriteFile(bad, []byte("not a checksum\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		for name, c := range map[string]struct{ version, sums, want string }{
			"version": {"banana", "testdata/checksums.txt", "not a version"},
			"missing": {"1.2.3", partial, "agentbell_darwin_arm64.tar.gz"},
			"bad":     {"1.2.3", bad, "not a checksum line"},
		} {
			err := run(c.version, c.sums, templateFile, &bytes.Buffer{})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s: %v; want an error with %q", name, err, c.want)
			}
		}
	})
}

// SPDX-License-Identifier: MIT

package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// binary creates dir/name with exactly size bytes.
func binary(t *testing.T, dir, name string, size int64) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
}

func TestChecksize(t *testing.T) {
	t.Run("SPEC-001-AC-42 checksize passes 10,485,760 bytes and fails 10,485,761", func(t *testing.T) {
		atLimit := t.TempDir()
		binary(t, filepath.Join(atLimit, "linux-amd64"), "agentbell", 10_485_760)
		binary(t, filepath.Join(atLimit, "windows-amd64"), "agentbell.exe", 10_485_760)
		if got := run([]string{atLimit}, io.Discard, io.Discard); got != 0 {
			t.Errorf("binaries of 10,485,760 bytes: exit %d; want 0", got)
		}

		overLimit := t.TempDir()
		binary(t, filepath.Join(overLimit, "linux-amd64"), "agentbell", 10_485_760)
		binary(t, filepath.Join(overLimit, "darwin-arm64"), "agentbell", 10_485_761)
		if got := run([]string{overLimit}, io.Discard, io.Discard); got != 1 {
			t.Errorf("one binary of 10,485,761 bytes: exit %d; want 1", got)
		}

		if got := run([]string{t.TempDir()}, io.Discard, io.Discard); got != 1 {
			t.Errorf("no binaries at all: exit %d; want 1 (a wrong path must not pass)", got)
		}
	})
}

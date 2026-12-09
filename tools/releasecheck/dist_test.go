// SPDX-License-Identifier: MIT

package releasecheck

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// distVar names the dist/ folder of a snapshot build; without it the checks of a build skip.
const distVar = "AGENTBELL_RELEASE_DIST"

// targets are the six release targets, os_arch (D1).
var targets = []string{"linux_amd64", "linux_arm64", "darwin_amd64", "darwin_arm64", "windows_amd64", "windows_arm64"}

// archiveName is the asset of target.
func archiveName(target string) string {
	if strings.HasPrefix(target, "windows_") {
		return "agentbell_" + target + ".zip"
	}
	return "agentbell_" + target + ".tar.gz"
}

// binaryName is the program's name in target's archive.
func binaryName(target string) string {
	if strings.HasPrefix(target, "windows_") {
		return "agentbell.exe"
	}
	return "agentbell"
}

// dist returns the snapshot's dist/ folder, or skips the test.
func dist(t *testing.T) string {
	t.Helper()
	dir := os.Getenv(distVar)
	if dir == "" {
		t.Skipf("%s is not set: CI's release-check job runs this on a snapshot build", distVar)
	}
	return dir
}

// metadata is dist/metadata.json, as far as the checks need it.
type metadata struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

func readMetadata(t *testing.T, dir string) metadata {
	t.Helper()
	var m metadata
	b, err := os.ReadFile(filepath.Join(dir, "metadata.json"))
	if err == nil {
		err = json.Unmarshal(b, &m)
	}
	if err != nil || m.Version == "" {
		t.Fatalf("metadata.json: %v, %+v", err, m)
	}
	return m
}

// checksums reads checksums.txt as file → lower-case hex, in file order.
func checksums(t *testing.T, dir string) (map[string]string, []string) {
	t.Helper()
	f, err := os.Open(filepath.Join(dir, "checksums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	sums := map[string]string{}
	var order []string
	s := bufio.NewScanner(f)
	for s.Scan() {
		hash, name, ok := strings.Cut(s.Text(), "  ")
		if !ok || len(hash) != 64 {
			t.Fatalf("checksums.txt: %q is not \"<sha256>  <file>\"", s.Text())
		}
		sums[name] = strings.ToLower(hash)
		order = append(order, name)
	}
	return sums, order
}

// archiveFiles returns the files in an archive, by name.
func archiveFiles(t *testing.T, path string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	if strings.HasSuffix(path, ".zip") {
		r, err := zip.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = r.Close() }()
		for _, f := range r.File {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				t.Fatal(err)
			}
			files[f.Name] = b
		}
		return files
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return files
		}
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		files[h.Name] = b
	}
}

// binaries returns the built binary of each target: dist/agentbell_<target>_<level>/<binary>.
func binaries(t *testing.T, dir string) map[string]string {
	t.Helper()
	found := map[string]string{}
	for _, target := range targets {
		matches, _ := filepath.Glob(filepath.Join(dir, "agentbell_"+target+"_*", binaryName(target)))
		if len(matches) != 1 {
			t.Fatalf("the %s binary: found %q; want one", target, matches)
		}
		found[target] = matches[0]
	}
	return found
}

// buildInfo is `go version -m` of a binary: its "build" settings and "dep" modules.
func buildInfo(t *testing.T, binary string) (settings map[string]string, deps []string) {
	t.Helper()
	out, err := exec.Command("go", "version", "-m", binary).Output()
	if err != nil {
		t.Fatalf("go version -m %s: %v", binary, err)
	}
	settings = map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Split(strings.TrimSpace(line), "\t")
		switch {
		case len(fields) >= 2 && fields[0] == "build":
			key, value, _ := strings.Cut(fields[1], "=")
			settings[key] = value
		case len(fields) >= 2 && fields[0] == "dep":
			deps = append(deps, fields[1])
		}
	}
	slices.Sort(deps)
	return settings, deps
}

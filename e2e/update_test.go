// SPDX-License-Identifier: MIT

package e2e

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

// versioned builds agentbell at version v into a folder of its own; the test is skipped where
// there is no Go toolchain.
func versioned(t *testing.T, v string) string {
	t.Helper()
	if os.Getenv(prebuiltVar) != "" {
		t.Skip("needs the Go toolchain to build with -ldflags")
	}
	bin, err := build(t.Context(), t.TempDir(), "-X main.version="+v)
	if err != nil {
		t.Fatal(err)
	}
	return bin
}

// releaseAsset is this OS's archive name (SPEC-Distribution-001 D1).
func releaseAsset() string {
	if runtime.GOOS == "windows" {
		return "agentbell_windows_" + runtime.GOARCH + ".zip"
	}
	return "agentbell_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
}

// pack makes this OS's archive holding the binary at bin, as the release does.
func pack(t *testing.T, bin string) []byte {
	t.Helper()
	if runtime.GOOS == "windows" {
		return packAs(t, bin, "agentbell.exe", true)
	}
	return packAs(t, bin, "agentbell", false)
}

// packAs makes an archive, a zip or a .tar.gz, holding the file at bin under name.
func packAs(t *testing.T, bin, name string, zipped bool) []byte {
	t.Helper()
	content, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if zipped {
		zw := zip.NewWriter(&b)
		w, err := zw.Create(name)
		if err == nil {
			_, err = w.Write(content)
		}
		if err != nil || zw.Close() != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	_, _ = tw.Write(content)
	if tw.Close() != nil || gz.Close() != nil {
		t.Fatal("can't pack the archive")
	}
	return b.Bytes()
}

// fakeGitHub serves a release: "latest" redirects to tag, the assets are under
// /releases/download/<tag>/, and /releases/latest/download/<asset> redirects there. It records
// every path asked for.
type fakeGitHub struct {
	*httptest.Server
	mu    sync.Mutex
	asked []string
}

func (g *fakeGitHub) paths() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.asked)
}

func newFakeGitHub(t *testing.T, tag string, assets map[string][]byte) *fakeGitHub {
	t.Helper()
	var sums strings.Builder
	for name, content := range assets {
		sum := sha256.Sum256(content)
		fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(sum[:]), name)
	}
	return newFakeGitHubSums(t, tag, assets, sums.String())
}

// newFakeGitHubSums is newFakeGitHub with a checksums.txt of the test's own.
func newFakeGitHubSums(t *testing.T, tag string, assets map[string][]byte, checksums string) *fakeGitHub {
	t.Helper()
	g := &fakeGitHub{}
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.asked = append(g.asked, r.URL.Path)
		g.mu.Unlock()
		prefix := "/releases/download/" + tag + "/"
		switch {
		case r.URL.Path == "/releases/latest":
			http.Redirect(w, r, "/releases/tag/"+tag, http.StatusFound)
		case strings.HasPrefix(r.URL.Path, "/releases/latest/download/"):
			http.Redirect(w, r, prefix+strings.TrimPrefix(r.URL.Path, "/releases/latest/download/"), http.StatusFound)
		case r.URL.Path == prefix+"checksums.txt":
			_, _ = w.Write([]byte(checksums))
		case strings.HasPrefix(r.URL.Path, prefix) && assets[strings.TrimPrefix(r.URL.Path, prefix)] != nil:
			_, _ = w.Write(assets[strings.TrimPrefix(r.URL.Path, prefix)])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(g.Close)
	return g
}

// standalone copies bin into a folder of its own, as the installer would put it.
func standalone(t *testing.T, bin string) string {
	t.Helper()
	content, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), filepath.Base(bin))
	if err := os.WriteFile(exe, content, 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

func TestUpdate(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-27 an up-to-date copy says so after one request", func(t *testing.T) {
		g := newFakeGitHub(t, "v1.2.3", nil)
		exe := standalone(t, versioned(t, "1.2.3"))
		r := runIn(t, with(isolatedEnv(t.TempDir()), map[string]string{"AGENTBELL_DOWNLOAD_BASE": g.URL + "/releases"}), exe, "update")
		if r.code != 0 || r.stdout != "✓ agentbell 1.2.3 is up to date.\n" || r.stderr != "" {
			t.Errorf("exit %d, stdout %q, stderr %q; want exit 0 and up to date", r.code, r.stdout, r.stderr)
		}
		if got := g.paths(); len(got) != 1 {
			t.Errorf("requests %q; want exactly one", got)
		}
	})

	t.Run("SPEC-Distribution-001-AC-28 --check says a newer release is there, and downloads nothing", func(t *testing.T) {
		g := newFakeGitHub(t, "v1.3.0", map[string][]byte{releaseAsset(): []byte("not downloaded")})
		exe := standalone(t, versioned(t, "1.2.3"))
		environ := with(isolatedEnv(t.TempDir()), map[string]string{"AGENTBELL_DOWNLOAD_BASE": g.URL + "/releases"})
		r := runIn(t, environ, exe, "update", "--check")
		if r.code != 0 || r.stdout != "↑ agentbell 1.3.0 is available (you have 1.2.3). Run: agentbell update\n" {
			t.Errorf("--check: exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
		}
		r = runIn(t, environ, exe, "update", "--check", "--json")
		if want := `{"schemaVersion":1,"method":"standalone","current":"1.2.3","latest":"1.3.0","result":"available","command":""}` + "\n"; r.code != 0 || r.stdout != want {
			t.Errorf("--check --json: exit %d, stdout %q; want %q", r.code, r.stdout, want)
		}
		for _, p := range g.paths() {
			if strings.Contains(p, "/download/") {
				t.Errorf("--check downloaded %s", p)
			}
		}
	})

	t.Run("SPEC-Distribution-001-AC-29 update --yes puts the new release in the same place", func(t *testing.T) {
		g := newFakeGitHub(t, "v1.3.0", map[string][]byte{releaseAsset(): pack(t, versioned(t, "1.3.0"))})
		exe := standalone(t, versioned(t, "1.2.3"))
		environ := with(isolatedEnv(t.TempDir()), map[string]string{"AGENTBELL_DOWNLOAD_BASE": g.URL + "/releases"})
		r := runIn(t, environ, exe, "update", "--yes")
		if r.code != 0 || r.stdout != "✓ Updated agentbell 1.2.3 → 1.3.0.\n" {
			t.Fatalf("update --yes: exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
		}
		if _, err := os.Stat(exe + ".new"); err == nil {
			t.Error("a .new file is left")
		}
		_, err := os.Stat(exe + ".old")
		if (runtime.GOOS == "windows") != (err == nil) {
			t.Errorf("after the update, .old: %v; want it on Windows only, until the next run", err)
		}
		if r := runIn(t, environ, exe, "version"); !strings.HasPrefix(r.stdout, "agentbell 1.3.0 ") {
			t.Errorf("the same path now reports %q; want 1.3.0", r.stdout)
		}
		if _, err := os.Stat(exe + ".old"); err == nil {
			t.Error("the run after the update left agentbell.exe.old")
		}
	})

	t.Run("SPEC-Distribution-001-AC-37 no other command makes a network request", func(t *testing.T) {
		var mu sync.Mutex
		var seen []string
		proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			seen = append(seen, r.Method+" "+r.URL.String())
			mu.Unlock()
			http.Error(w, "the test proxy refuses", http.StatusForbidden)
		}))
		defer proxy.Close()
		environ := with(isolatedEnv(t.TempDir()), map[string]string{
			"HTTP_PROXY": proxy.URL, "HTTPS_PROXY": proxy.URL, "http_proxy": proxy.URL, "https_proxy": proxy.URL, "NO_PROXY": "", "no_proxy": "",
		})
		for _, args := range [][]string{
			{"notify"}, {"test"}, {"setup", "--dry-run", "--all"}, {"status"}, {"doctor"}, {"config", "list"}, {"version"}, {"help"},
			append([]string{"run", "--"}, helper(t, helperEcho, "0")...),
		} {
			runIn(t, environ, agentbell, args...)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(seen) != 0 {
			t.Errorf("the proxy saw %q; want no request", seen)
		}
	})
}

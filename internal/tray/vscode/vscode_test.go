// SPDX-License-Identifier: MIT

package vscode

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestHelper(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-36 the package holds the manifest, package.json and the script, watching the folder given", func(t *testing.T) {
		dir := `C:\Users\Ada "Q"\AppData\Local\agentbell\vscode`
		z, err := zip.NewReader(bytes.NewReader(VSIX(dir)), int64(len(VSIX(dir))))
		if err != nil {
			t.Fatal(err)
		}
		files := map[string]string{}
		for _, f := range z.File {
			r, _ := f.Open()
			b, _ := io.ReadAll(r)
			files[f.Name] = string(b)
		}
		var names []string
		for n := range files {
			names = append(names, n)
		}
		slices.Sort(names)
		if want := []string{"[Content_Types].xml", "extension.vsixmanifest", "extension/extension.js", "extension/package.json"}; !slices.Equal(names, want) {
			t.Fatalf("files %q, want %q", names, want)
		}
		var pkg struct{ Name, Publisher, Version, Main string }
		if err := json.Unmarshal([]byte(files["extension/package.json"]), &pkg); err != nil || pkg.Publisher+"."+pkg.Name != ID || pkg.Version != Version || pkg.Main != "./extension.js" {
			t.Fatalf("package.json %+v %v", pkg, err)
		}
		if !strings.Contains(files["extension.vsixmanifest"], `Id="agentbell-go" Version="`+Version+`" Publisher="agentbell"`) {
			t.Fatal("the manifest names another extension")
		}
		quoted, _ := json.Marshal(dir)
		js := files["extension/extension.js"]
		if !strings.Contains(js, "const dir = "+string(quoted)+";") || strings.Contains(js, "AGENTBELL_DIR") {
			t.Fatalf("the script doesn't watch %s", quoted)
		}
	})

	t.Run("SPEC-Tray-001-AC-36 installed while VS Code's extensions folder holds a folder of it", func(t *testing.T) {
		ext := t.TempDir()
		if Installed(ext) || Installed("") {
			t.Fatal("installed in an empty folder")
		}
		if err := os.WriteFile(filepath.Join(ext, ID+"-0.9.0"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if Installed(ext) {
			t.Fatal("a file is not an extension")
		}
		if err := os.Mkdir(filepath.Join(ext, ID+"-"+Version), 0o700); err != nil {
			t.Fatal(err)
		}
		if !Installed(ext) {
			t.Fatal("not installed")
		}
		env := map[string]string{"VSCODE_EXTENSIONS": "/x/ext"}
		if got := ExtensionsDir(func(k string) string { return env[k] }, "/home/ada"); got != "/x/ext" {
			t.Fatalf("VSCODE_EXTENSIONS: %s", got)
		}
		if got := ExtensionsDir(func(string) string { return "" }, "/home/ada"); got != filepath.Join("/home/ada", ".vscode", "extensions") {
			t.Fatalf("default: %s", got)
		}
	})

	t.Run("SPEC-Tray-001-AC-36 install writes the package and runs code --install-extension; uninstall --uninstall-extension", func(t *testing.T) {
		cache, state := t.TempDir(), t.TempDir()
		var ran [][]string
		run := func(_ context.Context, argv []string) ([]byte, error) { ran = append(ran, argv); return nil, nil }
		if err := Install(t.Context(), run, cache, state); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(cache, "agentbell-go.vsix")
		if b, err := os.ReadFile(file); err != nil || !bytes.Equal(b, VSIX(Dir(state))) {
			t.Fatalf("package not written: %v", err)
		}
		if err := Uninstall(t.Context(), run); err != nil {
			t.Fatal(err)
		}
		want := [][]string{{"code", "--install-extension", file, "--force"}, {"code", "--uninstall-extension", ID}}
		if !slices.EqualFunc(ran, want, slices.Equal) {
			t.Fatalf("ran %q, want %q", ran, want)
		}
		failing := func(context.Context, []string) ([]byte, error) { return nil, errors.New("code exited with 1") }
		if Install(t.Context(), failing, cache, state) == nil || Uninstall(t.Context(), failing) == nil {
			t.Fatal("a failing code is no error")
		}
	})

	t.Run("SPEC-Tray-001-AC-36 ask writes a request with the pids, takes the window's answer, and leaves no file", func(t *testing.T) {
		dir := t.TempDir()
		stop := make(chan struct{})
		defer close(stop)
		go func() { // a VS Code window that has the terminal of pid 41; it answers a request once
			seen := map[string]bool{}
			for {
				select {
				case <-stop:
					return
				case <-time.After(5 * time.Millisecond):
				}
				reqs, _ := filepath.Glob(filepath.Join(dir, "go-*.json"))
				for _, r := range reqs {
					if seen[r] {
						continue
					}
					seen[r] = true
					var req struct {
						ID   string
						PIDs []int
						At   int64
					}
					b, _ := os.ReadFile(r)
					if json.Unmarshal(b, &req) != nil || !slices.Contains(req.PIDs, 41) || time.Since(time.UnixMilli(req.At)) > time.Minute {
						continue
					}
					_ = os.WriteFile(filepath.Join(dir, "done-"+req.ID+".json"), []byte(`{"terminal":"bash","window":"shop","folder":"/home/ada/shop"}`), 0o600)
				}
			}
		}()
		a, err := Ask(t.Context(), dir, []int{42, 41}, 2*time.Second)
		if err != nil || a != (Answer{Terminal: "bash", Window: "shop", Folder: "/home/ada/shop"}) {
			t.Fatalf("answer %+v %v", a, err)
		}
		start := time.Now()
		if _, err := Ask(t.Context(), dir, []int{7}, 100*time.Millisecond); !errors.Is(err, ErrNoAnswer) || time.Since(start) > time.Second {
			t.Fatalf("no window: %v after %v", err, time.Since(start))
		}
		time.Sleep(20 * time.Millisecond)
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Fatalf("left %d files", len(left))
		}
		old := filepath.Join(dir, "done-0123.json")
		_ = os.WriteFile(old, nil, 0o600)
		_ = os.Chtimes(old, time.Now().Add(-time.Hour), time.Now().Add(-time.Hour))
		_, _ = Ask(t.Context(), dir, []int{7}, 0)
		if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("an answer an hour old is left")
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := Ask(ctx, dir, []int{7}, time.Second); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled: %v", err)
		}
	})
}

// TestExtension runs the extension in a fake VS Code with Node.js: CI has Node; elsewhere the
// test is skipped without it.
func TestExtension(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("Node.js isn't on PATH; the extension test needs it")
		}
		t.Skip("Node.js isn't on PATH")
	}
	t.Run("SPEC-Tray-001-AC-36 the extension in a fake VS Code", func(t *testing.T) {
		watched := filepath.Join(t.TempDir(), `Jo's é`, "vscode") // made by the extension
		z, err := zip.NewReader(bytes.NewReader(VSIX(watched)), int64(len(VSIX(watched))))
		if err != nil {
			t.Fatal(err)
		}
		ext := filepath.Join(t.TempDir(), "extension.js")
		for _, f := range z.File {
			if f.Name == "extension/extension.js" {
				r, _ := f.Open()
				b, _ := io.ReadAll(r)
				if err := os.WriteFile(ext, b, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		run := exec.CommandContext(ctx, node, "--test", "--test-reporter=tap", filepath.Join("testdata", "extension_test.cjs"))
		run.Env = append(os.Environ(), "AGENTBELL_EXTENSION="+ext, "AGENTBELL_DIR="+watched)
		out, err := run.CombinedOutput()
		if err != nil || !bytes.Contains(out, []byte("# pass 2")) {
			t.Fatalf("node --test: %v\n%s", err, out)
		}
	})
}

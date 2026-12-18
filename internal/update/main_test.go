// SPDX-License-Identifier: MIT

package update_test

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
	"github.com/astro05/AgentBell/internal/update"
)

// The test binary also plays a downloaded agentbell: asked `version --json`, it answers as
// fakeVar says (a version, "exit1" or "hang"). With helperVar set it runs `agentbell update`
// itself, in a process of its own: for the proxy of AC-34, which Go reads from the environment
// once per process. A hanging fake first writes the time it started to the file hangStartedVar
// names, if any.
const (
	fakeVar        = "AGENTBELL_TEST_FAKE_VERSION"
	helperVar      = "AGENTBELL_TEST_UPDATE_HELPER"
	hangStartedVar = "AGENTBELL_TEST_HANG_STARTED"
)

func TestMain(m *testing.M) {
	if v := os.Getenv(fakeVar); v != "" && len(os.Args) > 1 && os.Args[1] == "version" {
		switch v {
		case "exit1":
			os.Exit(1)
		case "hang":
			if f := os.Getenv(hangStartedVar); f != "" {
				_ = os.WriteFile(f, []byte(time.Now().Format(time.RFC3339Nano)), 0o600)
			}
			time.Sleep(time.Hour)
		}
		fmt.Printf(`{"schemaVersion":1,"version":%q}`+"\n", v)
		os.Exit(0)
	}
	if os.Getenv(helperVar) != "" {
		exe := filepath.Join(os.Getenv(helperVar), program())
		os.Exit(cli.Run(context.Background(), []cli.Command{update.Command(update.Deps{
			Executable: func() (string, error) { return exe, nil },
			Home:       func() (string, error) { return os.Getenv(helperVar), nil },
		})}, os.Args[1:], cli.Env{
			Stdin: strings.NewReader(""), Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv,
			Build: cli.BuildInfo{Version: "1.2.3"},
		}))
	}
	os.Exit(m.Run())
}

// program is the executable's name on this OS.
func program() string {
	if runtime.GOOS == "windows" {
		return "agentbell.exe"
	}
	return "agentbell"
}

// asset is this OS's archive name.
func asset() string {
	if runtime.GOOS == "windows" {
		return "agentbell_" + runtime.GOOS + "_" + runtime.GOARCH + ".zip"
	}
	return "agentbell_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
}

// archive packs files (name → content) as this OS's asset is packed.
func archive(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	if runtime.GOOS == "windows" {
		zw := zip.NewWriter(&b)
		for name, content := range files {
			w, err := zw.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write(content)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write(content)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// selfBinary is this test binary: the downloaded agentbell of the fake releases.
func selfBinary(t *testing.T) []byte {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// release is what the fake GitHub serves.
type release struct {
	latest    string            // the tag "latest" redirects to; "": no Location
	assets    map[string][]byte // name → content, under /download/<tag>/
	checksums string            // "": computed from assets
	status    int               // non-zero: every request gets this status
	wait      time.Duration     // how long to wait before answering
}

// server serves r and counts the requests.
type server struct {
	*httptest.Server
	mu       sync.Mutex
	requests []string // paths
}

func (s *server) paths() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...)
}

func serve(t *testing.T, r release) *server {
	t.Helper()
	s := &server{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, req.URL.Path)
		s.mu.Unlock()
		if r.wait > 0 {
			select {
			case <-time.After(r.wait):
			case <-req.Context().Done():
				return
			}
		}
		if r.status != 0 {
			w.WriteHeader(r.status)
			return
		}
		switch {
		case req.URL.Path == "/releases/latest" && r.latest != "":
			http.Redirect(w, req, "/releases/tag/"+r.latest, http.StatusFound)
		case req.URL.Path == "/releases/latest":
			_, _ = w.Write([]byte("no redirect"))
		case strings.HasPrefix(req.URL.Path, "/releases/download/"):
			name := filepath.Base(req.URL.Path)
			if name == "checksums.txt" {
				_, _ = w.Write([]byte(r.sums()))
				return
			}
			content, ok := r.assets[name]
			if !ok {
				http.NotFound(w, req)
				return
			}
			_, _ = w.Write(content)
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func (r release) sums() string {
	if r.checksums != "" {
		return r.checksums
	}
	var b strings.Builder
	for name, content := range r.assets {
		sum := sha256.Sum256(content)
		fmt.Fprintf(&b, "%s  %s\n", hex.EncodeToString(sum[:]), name)
	}
	return b.String()
}

// goodRelease is tag with this OS's archive holding the test binary as agentbell.
func goodRelease(t *testing.T, tag string) release {
	t.Helper()
	return release{latest: tag, assets: map[string][]byte{asset(): archive(t, map[string][]byte{program(): selfBinary(t), "LICENSE": []byte("MIT")})}}
}

// install is a standalone copy of agentbell in a folder of its own.
type install struct {
	dir, exe string
	content  []byte
}

func newInstall(t *testing.T) install {
	t.Helper()
	dir := t.TempDir()
	in := install{dir: dir, exe: filepath.Join(dir, program()), content: []byte("the old agentbell")}
	if err := os.WriteFile(in.exe, in.content, 0o755); err != nil {
		t.Fatal(err)
	}
	return in
}

// untouched reports what changed in the install, "" when nothing did: the old binary is
// byte-identical and no .new is left.
func (in install) untouched() string {
	b, err := os.ReadFile(in.exe)
	if err != nil || !bytes.Equal(b, in.content) {
		return fmt.Sprintf("the binary changed (%v)", err)
	}
	if _, err := os.Stat(in.exe + ".new"); err == nil {
		return "a .new file is left"
	}
	return ""
}

// ran is what one update did.
type ran struct {
	exit           int
	stdout, stderr string
}

// options of one run.
type runOpts struct {
	current string // the running version; "": 1.2.3
	answer  string // a person at a line terminal types this; "": no terminal
	get     update.Get
	rename  func(string, string) error
	exe     string // "": the install's
	home    string
	vars    map[string]string
	colour  bool // stdout and stderr are terminals with colour
	// trayRunning is whether a Tray runs; restart, when not nil, is RestartTray.
	trayRunning bool
	restart     func(exe string) error
}

// run runs `agentbell update <args>` for in against s.
func run(t *testing.T, s *server, in install, o runOpts, args ...string) ran {
	t.Helper()
	exe := in.exe
	if o.exe != "" {
		exe = o.exe
	}
	current := o.current
	if current == "" {
		current = "1.2.3"
	}
	terminal := platform.TerminalNone
	if o.answer != "" {
		terminal = platform.TerminalLine
	}
	state := t.TempDir()
	var stdout, stderr bytes.Buffer
	deps := update.Deps{
		Get:         o.get,
		Executable:  func() (string, error) { return exe, nil },
		Home:        func() (string, error) { return o.home, nil },
		Rename:      o.rename,
		TrayRunning: func(cli.Env) bool { return o.trayRunning },
	}
	if o.restart != nil {
		deps.RestartTray = func(_ context.Context, _ cli.Env, exe string) error { return o.restart(exe) }
	}
	cmd := update.Command(deps)
	code := cli.Run(context.Background(), []cli.Command{cmd}, append([]string{"update"}, args...), cli.Env{
		Terminal: terminal,
		Stdin:    strings.NewReader(o.answer),
		Stdout:   &stdout,
		Stderr:   &stderr,
		Getenv: func(name string) string {
			switch name {
			case "AGENTBELL_DOWNLOAD_BASE":
				if s != nil {
					return s.URL + "/releases"
				}
			case "XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "LOCALAPPDATA", "APPDATA":
				return state
			}
			return o.vars[name]
		},
		Build: cli.BuildInfo{Version: current},
		Console: func(io.Writer) (int, bool) {
			if o.colour {
				return 100, true
			}
			return 0, false
		},
	})
	return ran{exit: code, stdout: stdout.String(), stderr: stderr.String()}
}

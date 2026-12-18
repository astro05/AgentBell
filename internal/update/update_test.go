// SPDX-License-Identifier: MIT

package update_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// failed reports a run that didn't end with exit 1 and code, "" when it did.
func (r ran) failedWith(code string) bool {
	return r.exit == 1 && strings.Contains(r.stderr, "("+code+")")
}

func TestChecksum(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-30 an archive whose checksum differs, or is missing, is never put in place", func(t *testing.T) {
		t.Setenv(fakeVar, "1.3.0")
		good := goodRelease(t, "v1.3.0")
		for name, r := range map[string]release{
			"a different checksum": {latest: "v1.3.0", assets: good.assets, checksums: strings.Repeat("0", 64) + "  " + asset() + "\n"},
			"no line for it":       {latest: "v1.3.0", assets: good.assets, checksums: strings.Repeat("0", 64) + "  agentbell_plan9_mips.tar.gz\n"},
		} {
			in := newInstall(t)
			got := run(t, serve(t, r), in, runOpts{}, "--yes")
			if !got.failedWith("E_CHECKSUM") {
				t.Errorf("%s: exit %d, stderr %q; want exit 1 with E_CHECKSUM", name, got.exit, got.stderr)
			}
			if why := in.untouched(); why != "" {
				t.Errorf("%s: %s", name, why)
			}
		}
	})
}

func TestVerify(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-31 a new binary that reports another version, fails or hangs is not put in place", func(t *testing.T) {
		// Everything before the wait (building the release, the download, the checksum, unpacking
		// a test binary) is slow on some runners, so the hang is timed from when the hanging binary
		// started. The message is given only once update's own 5 s deadline has passed.
		for _, fake := range []string{"9.9.9", "exit1", "hang"} {
			t.Setenv(fakeVar, fake)
			hangStarted := filepath.Join(t.TempDir(), "started")
			t.Setenv(hangStartedVar, hangStarted)
			in := newInstall(t)
			s := serve(t, goodRelease(t, "v1.3.0"))
			started := time.Now()
			got := run(t, s, in, runOpts{}, "--yes")
			ended := time.Now()
			if !got.failedWith("E_VERIFY") {
				t.Errorf("%s: exit %d, stderr %q; want exit 1 with E_VERIFY", fake, got.exit, got.stderr)
			}
			if fake == "hang" {
				if !strings.Contains(got.stderr, "didn't answer within 5 s") {
					t.Errorf("hang: stderr %q; want the 5 s wait named", got.stderr)
				}
				if took := ended.Sub(started); took < 5*time.Second {
					t.Errorf("hang: update gave up after %v; want at least 5 s", took)
				}
				if b, err := os.ReadFile(hangStarted); err != nil {
					t.Errorf("hang: the new binary never started: %v", err)
				} else if at, err := time.Parse(time.RFC3339Nano, string(b)); err != nil {
					t.Errorf("hang: start time %q: %v", b, err)
				} else if wait := ended.Sub(at); wait > 12*time.Second {
					t.Errorf("hang: update gave up %v after the new binary started; want about 5 s", wait)
				}
			}
			if why := in.untouched(); why != "" {
				t.Errorf("%s: %s", fake, why)
			}
		}
	})
}

func TestNetwork(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-34 network failures change nothing, and requests go through the proxy", func(t *testing.T) {
		t.Setenv(fakeVar, "1.3.0")
		good := goodRelease(t, "v1.3.0")

		// A server that refuses connections: a port that was just free.
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		closed := &server{Server: &httptest.Server{URL: "http://" + l.Addr().String()}}
		_ = l.Close()

		for _, c := range []struct {
			name string
			s    *server
			code string
		}{
			{"connection refused", closed, "E_NETWORK"},
			{"no headers within 10 s", serve(t, release{latest: "v1.3.0", wait: 15 * time.Second}), "E_NETWORK"},
			{"404 for the asset", serve(t, release{latest: "v1.3.0", assets: map[string][]byte{}}), "E_RELEASE_NOT_FOUND"},
			{"500", serve(t, release{status: http.StatusInternalServerError}), "E_NETWORK"},
			{"latest without Location", serve(t, release{assets: good.assets}), "E_RELEASE_NOT_FOUND"},
		} {
			in := newInstall(t)
			started := time.Now()
			got := run(t, c.s, in, runOpts{}, "--yes")
			if !got.failedWith(c.code) {
				t.Errorf("%s: exit %d, stderr %q; want exit 1 with %s", c.name, got.exit, got.stderr, c.code)
			}
			if took := time.Since(started); took > 13*time.Second {
				t.Errorf("%s: update took %v; want it to give up at 10 s", c.name, took)
			}
			if why := in.untouched(); why != "" {
				t.Errorf("%s: %s", c.name, why)
			}
		}

		// The proxy: a separate process, since Go reads the proxy variables once per process.
		var mu sync.Mutex
		var seen []string
		proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			mu.Lock()
			seen = append(seen, req.URL.String()+" "+req.UserAgent())
			mu.Unlock()
			if req.URL.Path == "/releases/latest" {
				w.Header().Set("Location", "http://agentbell.invalid/releases/tag/v1.2.3")
				w.WriteHeader(http.StatusFound)
				return
			}
			http.NotFound(w, req)
		}))
		defer proxy.Close()
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, self, "update")
		cmd.Env = append(os.Environ(), helperVar+"="+t.TempDir(), "HTTP_PROXY="+proxy.URL, "HTTPS_PROXY="+proxy.URL,
			"NO_PROXY=", "no_proxy=", "AGENTBELL_DOWNLOAD_BASE=http://agentbell.invalid/releases")
		out, err := cmd.CombinedOutput()
		mu.Lock()
		defer mu.Unlock()
		if err != nil || !strings.Contains(string(out), "agentbell 1.2.3 is up to date.") {
			t.Errorf("update through the proxy: %v, output %q; want up to date", err, out)
		}
		if want := []string{"http://agentbell.invalid/releases/latest agentbell/1.2.3"}; !slices.Equal(seen, want) {
			t.Errorf("the proxy saw %q; want %q", seen, want)
		}
	})
}

func TestConfirm(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-35 update asks first; a downgrade says so; a bad version is a usage error", func(t *testing.T) {
		t.Setenv(fakeVar, "1.3.0")
		s := serve(t, goodRelease(t, "v1.3.0"))

		in := newInstall(t)
		if got := run(t, s, in, runOpts{}); got.exit != 2 || !strings.Contains(got.stderr, "(E_NEEDS_TERMINAL)") || !strings.Contains(got.stderr, "--yes") {
			t.Errorf("no terminal, no --yes: exit %d, stderr %q; want exit 2 with E_NEEDS_TERMINAL naming --yes", got.exit, got.stderr)
		}
		got := run(t, s, in, runOpts{answer: "n\n"})
		if got.exit != 0 || got.stderr != "? Update agentbell 1.2.3 → 1.3.0? [y/N] " {
			t.Errorf("answer n: exit %d, stderr %q; want exit 0 after the question", got.exit, got.stderr)
		}
		if why := in.untouched(); why != "" {
			t.Errorf("after n: %s", why)
		}

		t.Setenv(fakeVar, "1.2.0")
		older := goodRelease(t, "v1.3.0")
		older.assets = map[string][]byte{asset(): older.assets[asset()]}
		s = serve(t, older)
		got = run(t, s, in, runOpts{current: "1.3.0", answer: "n\n"}, "--version", "v1.2.0")
		if got.stderr != "? Downgrade agentbell 1.3.0 → 1.2.0? [y/N] " {
			t.Errorf("--version v1.2.0 on 1.3.0: stderr %q; want the downgrade question", got.stderr)
		}
		got = run(t, s, in, runOpts{current: "1.3.0"}, "--version", "v1.2.0", "--yes")
		if b, _ := os.ReadFile(in.exe); got.exit != 0 || bytes.Equal(b, in.content) || got.stdout != "✓ Updated agentbell 1.3.0 → 1.2.0.\n" {
			t.Errorf("--version v1.2.0 --yes: exit %d, stdout %q, stderr %q; want 1.2.0 installed", got.exit, got.stdout, got.stderr)
		}

		if got := run(t, s, newInstall(t), runOpts{}, "--version", "banana"); got.exit != 2 || !strings.Contains(got.stderr, "(E_USAGE)") {
			t.Errorf("--version banana: exit %d, stderr %q; want E_USAGE", got.exit, got.stderr)
		}
	})
}

func TestTray(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-40 after the swap a running Tray is started again from the new program", func(t *testing.T) {
		t.Setenv(fakeVar, "1.3.0")
		s := serve(t, goodRelease(t, "v1.3.0"))
		in := newInstall(t)
		var calls []string
		restart := func(exe string) error {
			b, _ := os.ReadFile(exe)
			calls = append(calls, exe+" swapped="+fmt.Sprint(!bytes.Equal(b, in.content)))
			return nil
		}
		got := run(t, s, in, runOpts{trayRunning: true, restart: restart}, "--yes")
		want := "✓ Updated agentbell 1.2.3 → 1.3.0.\n✓ Restarted the tray.\n"
		if got.exit != 0 || got.stdout != want || !slices.Equal(calls, []string{in.exe + " swapped=true"}) {
			t.Errorf("update --yes with a Tray: exit %d, stdout %q, calls %q; want %q and one restart from the new program", got.exit, got.stdout, calls, want)
		}

		calls = nil
		in = newInstall(t)
		got = run(t, s, in, runOpts{trayRunning: true, restart: restart}, "--yes", "--json")
		if got.exit != 0 || !strings.Contains(got.stdout, `"trayRestarted":true`) || len(calls) != 1 {
			t.Errorf("update --yes --json with a Tray: exit %d, stdout %q; want trayRestarted true", got.exit, got.stdout)
		}
		calls = nil
		got = run(t, s, newInstall(t), runOpts{trayRunning: false, restart: restart}, "--yes", "--json")
		if got.exit != 0 || !strings.Contains(got.stdout, `"trayRestarted":false`) || len(calls) != 0 {
			t.Errorf("update --yes --json without a Tray: exit %d, stdout %q, calls %q; want trayRestarted false and no restart", got.exit, got.stdout, calls)
		}
		if got := run(t, s, newInstall(t), runOpts{}, "--check", "--json"); strings.Contains(got.stdout, "trayRestarted") {
			t.Errorf("update --check --json: %q; want no trayRestarted before an update", got.stdout)
		}
	})

	t.Run("SPEC-Distribution-001-AC-41 a Tray that can't be restarted is a line to act on, not a failed update", func(t *testing.T) {
		t.Setenv(fakeVar, "1.3.0")
		s := serve(t, goodRelease(t, "v1.3.0"))
		in := newInstall(t)
		got := run(t, s, in, runOpts{trayRunning: true, restart: func(string) error { return errors.New("the AgentBell tray (pid 7) didn't stop") }}, "--yes")
		want := "✓ Updated agentbell 1.2.3 → 1.3.0.\n! Restart the tray: agentbell tray --stop, then agentbell tray\n"
		if b, _ := os.ReadFile(in.exe); got.exit != 0 || got.stdout != want || bytes.Equal(b, in.content) {
			t.Errorf("update --yes, restart failing: exit %d, stdout %q; want 0, %q and the program updated", got.exit, got.stdout, want)
		}
	})
}

func TestPause(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-45 update --pause is the text report, and waits only in a terminal", func(t *testing.T) {
		t.Setenv(fakeVar, "1.3.0")
		s := serve(t, goodRelease(t, "v1.3.0"))
		in := newInstall(t)
		got := run(t, s, in, runOpts{}, "--yes", "--pause")
		if want := "✓ Updated agentbell 1.2.3 → 1.3.0.\n"; got.exit != 0 || got.stdout != want {
			t.Errorf("update --yes --pause, stdin not a terminal: exit %d, stdout %q; want 0, %q and no wait", got.exit, got.stdout, want)
		}
		got = run(t, s, newInstall(t), runOpts{}, "--json", "--pause")
		if got.exit != 2 || !strings.Contains(got.stderr, "(E_USAGE)") {
			t.Errorf("update --json --pause: exit %d, stderr %q; want 2 and E_USAGE", got.exit, got.stderr)
		}
	})
}

func TestPermission(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-36 a folder that can't be written is told before any download", func(t *testing.T) {
		t.Setenv(fakeVar, "1.3.0")
		s := serve(t, goodRelease(t, "v1.3.0"))
		in := newInstall(t)
		readOnly(t, in.dir)
		got := run(t, s, in, runOpts{}, "--yes")
		if !got.failedWith("E_PERMISSION") || !strings.Contains(got.stderr, "install script") {
			t.Errorf("exit %d, stderr %q; want E_PERMISSION with a suggestion", got.exit, got.stderr)
		}
		if why := in.untouched(); why != "" {
			t.Error(why)
		}
		for _, p := range s.paths() {
			if strings.Contains(p, "/download/") {
				t.Errorf("update downloaded %s", p)
			}
		}
	})
}

func TestArchive(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-38 an archive too big, without agentbell, or truncated is refused", func(t *testing.T) {
		t.Setenv(fakeVar, "1.3.0")
		whole := archive(t, map[string][]byte{program(): selfBinary(t)})
		for name, content := range map[string][]byte{
			"40 MiB":             bytes.Repeat([]byte{0x5a}, 40<<20),
			"without the binary": archive(t, map[string][]byte{"LICENSE": []byte("MIT"), "README.md": []byte("hi")}),
			"truncated":          whole[:len(whole)/2],
		} {
			in := newInstall(t)
			got := run(t, serve(t, release{latest: "v1.3.0", assets: map[string][]byte{asset(): content}}), in, runOpts{}, "--yes")
			if !got.failedWith("E_ARCHIVE") {
				t.Errorf("%s: exit %d, stderr %q; want E_ARCHIVE", name, got.exit, got.stderr)
			}
			if why := in.untouched(); why != "" {
				t.Errorf("%s: %s", name, why)
			}
		}
	})
}

// The Windows half of the swap is in swap_windows_test.go; this is the update that works.
func TestUpdate(t *testing.T) {
	t.Run("an update puts the new binary in place", func(t *testing.T) {
		t.Setenv(fakeVar, "1.3.0")
		in := newInstall(t)
		got := run(t, serve(t, goodRelease(t, "v1.3.0")), in, runOpts{}, "--yes")
		if got.exit != 0 || got.stdout != "✓ Updated agentbell 1.2.3 → 1.3.0.\n" {
			t.Fatalf("exit %d, stdout %q, stderr %q", got.exit, got.stdout, got.stderr)
		}
		if b, _ := os.ReadFile(in.exe); !bytes.Equal(b, selfBinary(t)) {
			t.Error("the new binary is not in place")
		}
		_, err := os.Stat(in.exe + ".old")
		if (runtime.GOOS == "windows") != (err == nil) {
			t.Errorf("after the update, .old: %v; want it on Windows only", err)
		}
	})
}

func TestUpdateLook(t *testing.T) {
	t.Run("on a terminal with colour the marks are coloured, the words unchanged (D16)", func(t *testing.T) {
		t.Setenv(fakeVar, "1.3.0")
		s := serve(t, goodRelease(t, "v1.3.0"))
		in := newInstall(t)
		for _, c := range []struct {
			name           string
			o              runOpts
			args           []string
			stdout, stderr string
		}{
			{"up to date", runOpts{current: "1.3.0", colour: true}, nil, "\x1b[32m✓\x1b[0m agentbell 1.3.0 is up to date.\n", ""},
			{"available", runOpts{colour: true}, []string{"--check"}, "\x1b[36m↑\x1b[0m agentbell 1.3.0 is available (you have 1.2.3). Run: agentbell update\n", ""},
			{"asked", runOpts{colour: true, answer: "n\n"}, nil, "", "\x1b[36m?\x1b[0m Update agentbell 1.2.3 → 1.3.0? [y/N] "},
			{"updated", runOpts{colour: true}, []string{"--yes"}, "\x1b[32m✓\x1b[0m Updated agentbell 1.2.3 → 1.3.0.\n", ""},
		} {
			if got := run(t, s, in, c.o, c.args...); got.exit != 0 || got.stdout != c.stdout || got.stderr != c.stderr {
				t.Errorf("%s: exit %d, stdout %q, stderr %q; want exit 0, stdout %q, stderr %q", c.name, got.exit, got.stdout, got.stderr, c.stdout, c.stderr)
			}
		}
	})
}

// SPDX-License-Identifier: MIT

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The test binary also plays the agentbell that the installers download: with fakeAgentbellVar
// naming a file, it appends its arguments to that file as one line, and answers `version` as
// release 1.2.3 would. helperSleep makes it a program that keeps running, as a Hook's does.
const (
	fakeAgentbellVar = "AGENTBELL_E2E_FAKE_AGENTBELL"
	helperSleep      = "e2e-sleep"
	fakeVersion      = "1.2.3"
)

// fakeAgentbell acts as the downloaded agentbell when the test asked for it, and exits.
func fakeAgentbell() {
	record := os.Getenv(fakeAgentbellVar)
	if record == "" {
		return
	}
	args := os.Args[1:]
	if f, err := os.OpenFile(record, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		_, _ = fmt.Fprintln(f, strings.Join(args, " "))
		_ = f.Close()
	}
	if len(args) > 0 && args[0] == "version" {
		if slices.Contains(args, "--json") {
			fmt.Printf(`{"schemaVersion":1,"version":%q,"commit":"fake","date":"unknown","os":%q,"arch":%q}`+"\n", fakeVersion, runtime.GOOS, runtime.GOARCH)
		} else {
			fmt.Printf("agentbell %s (fake, unknown, %s/%s)\n", fakeVersion, runtime.GOOS, runtime.GOARCH)
		}
	}
	os.Exit(0)
}

// sleepHelper keeps running for a while, when asked to: the milliseconds of its argument, else
// runTimeout.
func sleepHelper(args []string) {
	if len(args) == 0 || args[0] != helperSleep || len(args) > 2 {
		return
	}
	wait := runTimeout
	if len(args) == 2 {
		ms, err := strconv.Atoi(args[1])
		if err != nil {
			return
		}
		wait = time.Duration(ms) * time.Millisecond
	}
	time.Sleep(wait)
	os.Exit(0)
}

// The release assets of every target: archives that hold this test binary as agentbell. They
// are made once, and only when a test asks for them.
var (
	fakeAssetsOnce sync.Once
	fakeAssets     map[string][]byte
)

func installerAssets(t *testing.T) map[string][]byte {
	t.Helper()
	fakeAssetsOnce.Do(func() {
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		fakeAssets = map[string][]byte{}
		tarball := packAs(t, self, "agentbell", false)
		zipped := packAs(t, self, "agentbell.exe", true)
		for _, target := range []string{"linux_amd64", "linux_arm64", "darwin_amd64", "darwin_arm64"} {
			fakeAssets["agentbell_"+target+".tar.gz"] = tarball
		}
		for _, target := range []string{"windows_amd64", "windows_arm64"} {
			fakeAssets["agentbell_"+target+".zip"] = zipped
		}
	})
	return fakeAssets
}

// requested lists the assets the server served, by name: a request to /releases/latest/download/,
// which only redirects to the tag's file, is left out.
func (g *fakeGitHub) requested() []string {
	var names []string
	for _, p := range g.paths() {
		if name := filepath.Base(p); strings.HasPrefix(name, "agentbell_") && !strings.Contains(p, "/latest/") {
			names = append(names, name)
		}
	}
	return names
}

// recorded is what the fake agentbell was asked to do, one call a line.
func recorded(t *testing.T, record string) []string {
	t.Helper()
	b, err := os.ReadFile(record)
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// SPDX-License-Identifier: MIT

package e2e

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/astro05/AgentBell/internal/setup/edit"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

// The test build of agentbell (-tags e2efake) knows no real Agent: its Agents are the fakes a
// test describes in a variable. That is how setup, uninstall and status are run here, as a user
// runs them, without one real Agent's files.
const (
	fakeAgentsVar = "E2EFAKE_AGENTS"
	fakeRecordVar = "E2EFAKE_RECORD"
	// prebuiltFakeVar is prebuiltVar for the test build.
	prebuiltFakeVar = "AGENTBELL_E2E_FAKE_BIN"
)

var fakeBuild struct {
	once sync.Once
	bin  string
	err  error
}

// fakebell returns the test build, made on first use.
func fakebell(t *testing.T) string {
	t.Helper()
	fakeBuild.once.Do(func() {
		if fakeBuild.bin = os.Getenv(prebuiltFakeVar); fakeBuild.bin != "" {
			return
		}
		if os.Getenv(prebuiltVar) != "" {
			return // a machine without the Go toolchain, and no test build was brought along
		}
		dir := filepath.Join(filepath.Dir(agentbell), "fake")
		if fakeBuild.err = os.MkdirAll(dir, 0o700); fakeBuild.err == nil {
			fakeBuild.bin, fakeBuild.err = build(context.Background(), dir, "", "e2efake")
		}
	})
	if fakeBuild.err != nil {
		t.Fatal(fakeBuild.err)
	}
	if fakeBuild.bin == "" {
		t.Skipf("needs the test build of agentbell: set %s", prebuiltFakeVar)
	}
	return fakeBuild.bin
}

// machine is one home folder with fake Agents in it.
type machine struct {
	home    string
	environ []string
	record  string // what the test build did outside HOME, a line each
	config  string // the config file (AGENTBELL_CONFIG)
}

// The fake Agents most tests use.
func fakeJSON() *setuptest.Fake {
	return &setuptest.Fake{ID: "fake-json", Name: "Fake JSON", Format: edit.FormatJSON, Argv: true, File: ".fake-json/settings.json"}
}

func fakeTOML() *setuptest.Fake {
	return &setuptest.Fake{ID: "fake-toml", Name: "Fake TOML", Format: edit.FormatTOML, File: ".fake-toml/config.toml"}
}

// newMachine makes a home folder in which every fake that can have a Hook is installed (its
// folder is there), unless absent names it.
func newMachine(t *testing.T, fakes []*setuptest.Fake, absent ...string) machine {
	t.Helper()
	home := t.TempDir()
	list, err := json.Marshal(fakes)
	if err != nil {
		t.Fatal(err)
	}
	m := machine{home: home, record: filepath.Join(t.TempDir(), "record"), config: filepath.Join(t.TempDir(), "config.json")}
	// A config file: setup on this machine is not the First setup, unless a test removes it.
	if err := os.WriteFile(m.config, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.environ = with(isolatedEnv(home), map[string]string{fakeAgentsVar: string(list), fakeRecordVar: m.record, configVar: m.config})
	for _, f := range fakes {
		gone := false
		for _, id := range absent {
			gone = gone || id == f.ID
		}
		if !gone {
			if err := os.MkdirAll(filepath.Dir(m.path(f.File)), 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	return m
}

// path is where the machine has the file name, given below home with slashes.
func (m machine) path(name string) string {
	return filepath.Join(m.home, filepath.FromSlash(name))
}

// run runs the test build with args on the machine.
func (m machine) run(t *testing.T, args ...string) result {
	t.Helper()
	return runIn(t, m.environ, fakebell(t), args...)
}

// offPath takes every folder that holds an agentbell out of the machine's PATH, so that a test of
// "not on PATH" says the same on a computer where AgentBell is installed.
func (m machine) offPath(t *testing.T) machine {
	t.Helper()
	for _, kv := range m.environ {
		name, value, _ := strings.Cut(kv, "=")
		if !strings.EqualFold(name, "PATH") {
			continue
		}
		var keep []string
		for _, dir := range filepath.SplitList(value) {
			held := false
			for _, file := range []string{"agentbell", "agentbell.exe"} {
				if info, err := os.Stat(filepath.Join(dir, file)); err == nil && !info.IsDir() {
					held = true
				}
			}
			if !held {
				keep = append(keep, dir)
			}
		}
		m.environ = with(m.environ, map[string]string{name: strings.Join(keep, string(os.PathListSeparator))})
		return m
	}
	return m
}

// onPath puts the test build on the machine's PATH, as an installed agentbell is.
func (m machine) onPath(t *testing.T) machine {
	t.Helper()
	dir := filepath.Dir(fakebell(t))
	for _, kv := range m.environ {
		if name, value, _ := strings.Cut(kv, "="); strings.EqualFold(name, "PATH") {
			m.environ = with(m.environ, map[string]string{name: dir + string(os.PathListSeparator) + value})
			return m
		}
	}
	m.environ = with(m.environ, map[string]string{"PATH": dir})
	return m
}

// agentFiles is tree without AgentBell's own folders: a command that is refused writes a record
// of that in the log, and nothing else.
func (m machine) agentFiles(t *testing.T) map[string]string {
	t.Helper()
	found := m.tree(t)
	for name := range found {
		if strings.HasPrefix(name, "AppData/") || strings.HasPrefix(name, ".local/") {
			delete(found, name)
		}
	}
	return found
}

// tree is every file below the home folder with what it holds, and every folder.
func (m machine) tree(t *testing.T) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(m.home, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(m.home, path)
		if d.IsDir() {
			found[filepath.ToSlash(rel)+"/"] = ""
			return nil
		}
		b, err := os.ReadFile(path)
		found[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// changed lists the paths that differ between two trees.
func changed(before, after map[string]string) []string {
	var names []string
	for name, content := range after {
		if was, ok := before[name]; !ok || was != content {
			names = append(names, name)
		}
	}
	for name := range before {
		if _, ok := after[name]; !ok {
			names = append(names, name+" (gone)")
		}
	}
	sort.Strings(names)
	return names
}

// ownFiles are AgentBell's own places for the home folder of isolatedEnv.
func ownFiles(home string) (config, state, cache string) {
	if runtime.GOOS == "windows" {
		local := filepath.Join(home, "AppData", "Local", "agentbell")
		return filepath.Join(home, "AppData", "Roaming", "agentbell", "config.json"), local, filepath.Join(local, "cache")
	}
	return filepath.Join(home, ".config", "agentbell", "config.json"),
		filepath.Join(home, ".local", "state", "agentbell"),
		filepath.Join(home, ".cache", "agentbell")
}

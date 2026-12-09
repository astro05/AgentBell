// SPDX-License-Identifier: MIT

package setuptest

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// Fixture is one state of an Agent's files for Run to start from.
type Fixture struct {
	Name  string
	Files map[string][]byte // path relative to HOME, with slashes → bytes; nil value = absent
	Env   map[string]string
	// WantChecks are expectations that differ per Agent and fixture, by name:
	// CheckBroken: a file of the fixture can't be read, so Install must refuse with E_PARSE;
	// CheckNeedsTrust: once installed, the Hook's state is needs-trust.
	WantChecks []string
}

// The names of WantChecks.
const (
	CheckBroken     = "broken"
	CheckNeedsTrust = "needs-trust"
)

// Run checks, for one Integration and one fixture (a temp HOME with the Agent's files):
// install → files parse and Check is installed; install again → no change;
// remove → every file byte-identical to the fixture (or absent if it was absent), backups as D5;
// fixture with foreign entries and comments → untouched; broken file → E_PARSE and no write;
// dry run → nothing written.
func Run(t *testing.T, in setup.Integration, fx Fixture) {
	t.Helper()
	run(t, in, fx)
}

// reporter is the part of testing.T that the suite uses; its own test puts a recorder there.
type reporter interface {
	Helper()
	Errorf(format string, args ...any)
	TempDir() string
}

// machine is the temporary HOME of one run.
type machine struct {
	t    reporter
	name string // the fixture, for messages
	home string
	sys  setup.System
	in   setup.Integration
}

func run(t reporter, in setup.Integration, fx Fixture) {
	t.Helper()
	m := machine{t: t, name: in.AgentID() + ", fixture " + fx.Name, home: filepath.Join(t.TempDir(), "home dir é"), in: in}
	for name, content := range fx.Files {
		if content == nil {
			continue
		}
		path := filepath.Join(m.home, filepath.FromSlash(name))
		if os.MkdirAll(filepath.Dir(path), 0o700) != nil || os.WriteFile(path, content, 0o644) != nil {
			t.Errorf("%s: the fixture file %s can't be written", m.name, name)
			return
		}
	}
	if os.MkdirAll(m.home, 0o700) != nil {
		t.Errorf("%s: the home folder can't be made", m.name)
		return
	}
	getenv := func(name string) string {
		// A variable of the fixture may point into the temporary HOME.
		return strings.ReplaceAll(fx.Env[name], "$HOME", m.home)
	}
	m.sys = setup.NewSystem(runtime.GOOS, m.home, getenv, func(context.Context, []string) string { return "" })
	m.sys.LookPath = func(string) (string, error) { return "", fs.ErrNotExist }
	// The program a Hook runs, at a path with a space and a letter outside ASCII (EC-17), and
	// outside HOME, where the files are compared.
	first := setup.HookCommand{Exe: m.program("bin one é")}
	second := setup.HookCommand{Exe: m.program("bin two")}
	if first.Exe == "" || second.Exe == "" {
		return
	}
	ctx := context.Background()
	fixture := m.snapshot()

	if slices.Contains(fx.WantChecks, CheckBroken) {
		_, err := in.Install(ctx, m.sys, first)
		if code(err) != edit.CodeParse {
			t.Errorf("%s: Install on a file that can't be read returned %v; want E_PARSE", m.name, err)
		}
		if st := in.Check(ctx, m.sys, first); st.State != setup.HookBlocked || st.Problem == "" {
			t.Errorf("%s: Check on a file that can't be read is %q, problem %q; want blocked and its code", m.name, st.State, st.Problem)
		}
		m.same("after the refused setup", fixture)
		return
	}

	// A dry run writes nothing.
	changes, err := in.Install(ctx, m.sys, first)
	if err != nil || len(changes) == 0 {
		t.Errorf("%s: Install returned %d changes, %v; want at least one and no error", m.name, len(changes), err)
		return
	}
	for _, c := range changes {
		if len(c.Summary) == 0 {
			t.Errorf("%s: the change of %s has no summary line", m.name, c.Path)
		}
	}
	for _, r := range edit.Apply(changes, edit.ApplyOptions{DryRun: true}) {
		if r.Err != nil {
			t.Errorf("%s: a dry run of setup: %v", m.name, r.Err)
		}
	}
	m.same("after a dry run", fixture)

	// Setup: the Hooks are there, and nothing of the user's has gone.
	if !m.apply("setup", changes, false) {
		return
	}
	want := setup.HookInstalled
	if slices.Contains(fx.WantChecks, CheckNeedsTrust) {
		want = setup.HookNeedsTrust
	}
	if st := in.Check(ctx, m.sys, first); st.State != want {
		t.Errorf("%s: after setup Check is %q (events %v); want %q", m.name, st.State, st.Events, want)
	}
	installed := m.snapshot()
	for name, before := range fixture {
		if !within(before, installed[name]) {
			t.Errorf("%s: after setup %s no longer holds everything it held: bytes of the user's were changed or dropped", m.name, name)
		}
		if strings.HasPrefix(filepath.Base(name), "agentbell.") {
			continue
		}
		if backup, changed := installed[name+edit.BackupSuffix], !bytes.Equal(before, installed[name]); changed && !bytes.Equal(backup, before) {
			t.Errorf("%s: %s was changed without a backup of its bytes", m.name, name)
		}
	}

	// Setup again changes nothing.
	if again, err := in.Install(ctx, m.sys, first); err != nil || len(again) != 0 {
		t.Errorf("%s: a second Install returned %d changes, %v; want none", m.name, len(again), err)
	}

	// Another program path: the Hooks are replaced, not doubled.
	if moved, err := in.Install(ctx, m.sys, second); err != nil {
		t.Errorf("%s: Install with another program path: %v", m.name, err)
	} else if len(moved) > 0 {
		if !m.apply("the update", moved, true) {
			return
		}
		if st := in.Check(ctx, m.sys, second); st.State != want {
			t.Errorf("%s: after the update Check is %q; want %q", m.name, st.State, want)
		}
		if st := in.Check(ctx, m.sys, first); st.State == want {
			t.Errorf("%s: after the update the Hooks still match the old program path", m.name)
		}
	}

	// Uninstall: every file is as the fixture had it, and the backups are gone.
	removal, err := in.Remove(ctx, m.sys)
	if err != nil || len(removal) == 0 {
		t.Errorf("%s: Remove returned %d changes, %v; want at least one and no error", m.name, len(removal), err)
		return
	}
	if !m.apply("uninstall", removal, true) {
		return
	}
	m.same("after uninstall", fixture)
	if st := in.Check(ctx, m.sys, second); st.State != setup.HookAbsent {
		t.Errorf("%s: after uninstall Check is %q; want absent", m.name, st.State)
	}
	if again, err := in.Remove(ctx, m.sys); err != nil || len(again) != 0 {
		t.Errorf("%s: a second Remove returned %d changes, %v; want none", m.name, len(again), err)
	}
}

// program makes an empty file to stand for the agentbell program in a folder of its own next to
// HOME, and returns its path; "" when it can't.
func (m machine) program(folder string) string {
	m.t.Helper()
	path := filepath.Join(filepath.Dir(m.home), folder, "agentbell")
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil || os.WriteFile(path, nil, 0o755) != nil {
		m.t.Errorf("%s: the stand-in for the program can't be written", m.name)
		return ""
	}
	return path
}

// apply writes changes as Setup does: touched says that the files hold AgentBell's entries
// already. It reports whether all were written.
func (m machine) apply(step string, changes []edit.Change, touched bool) bool {
	m.t.Helper()
	for i := range changes {
		changes[i].NoBackup = touched
	}
	ok := true
	for _, r := range edit.Apply(changes, edit.ApplyOptions{}) {
		if r.Err != nil {
			m.t.Errorf("%s: %s: %s: %v", m.name, step, r.Path, r.Err)
			ok = false
		}
	}
	return ok
}

// snapshot is every file below HOME: its path, relative and with slashes, and its bytes.
func (m machine) snapshot() map[string][]byte {
	m.t.Helper()
	files := map[string][]byte{}
	err := filepath.WalkDir(m.home, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		rel, _ := filepath.Rel(m.home, path)
		files[filepath.ToSlash(rel)] = content
		return err
	})
	if err != nil {
		m.t.Errorf("%s: the home folder can't be read: %v", m.name, err)
	}
	return files
}

// same reports every file that is not as want has it, naming the first byte that differs.
func (m machine) same(when string, want map[string][]byte) {
	m.t.Helper()
	got := m.snapshot()
	// In the order of the names: the same mistake is always reported the same way.
	names := make([]string, 0, len(got))
	for name := range got {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		content := got[name]
		before, was := want[name]
		switch {
		case !was:
			m.t.Errorf("%s: %s there is a file the fixture doesn't have: %s", m.name, when, name)
		case !bytes.Equal(content, before):
			at := 0
			for at < len(content) && at < len(before) && content[at] == before[at] {
				at++
			}
			m.t.Errorf("%s: %s %s differs from the fixture at byte %d", m.name, when, name, at)
		}
	}
	gone := make([]string, 0, len(want))
	for name := range want {
		if _, is := got[name]; !is {
			gone = append(gone, name)
		}
	}
	slices.Sort(gone)
	for _, name := range gone {
		m.t.Errorf("%s: %s the fixture's file %s is gone", m.name, when, name)
	}
}

// within reports whether every byte of part is in whole, in order: nothing was changed or
// dropped, whatever was added.
func within(part, whole []byte) bool {
	at := 0
	for _, b := range whole {
		if at < len(part) && part[at] == b {
			at++
		}
	}
	return at == len(part)
}

// code is the code of an edit error; "" for another error or none.
func code(err error) string {
	var coded *edit.Error
	if errors.As(err, &coded) {
		return coded.Code
	}
	return ""
}

// SPDX-License-Identifier: MIT

package desktop_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The test binary doubles as the fake notifier programs: copied under a program's name, with
// that name listed in fakesVar, it acts as the program instead of running tests.
const (
	fakesVar  = "AGENTBELL_TEST_FAKE_NOTIFIERS" // e.g. "osascript=ok,notify-send=fail"
	recordVar = "AGENTBELL_TEST_RECORD"         // the file each fake appends its arguments to, as a line of JSON
)

func TestMain(m *testing.M) {
	// The last part of the program's path, whichever way its slashes lean: a test on Linux
	// keeps a fake "powershell.exe" under a Windows-style path.
	name := os.Args[0][strings.LastIndexAny(os.Args[0], `/\`)+1:]
	name = strings.TrimSuffix(name, ".exe")
	for _, fake := range strings.Split(os.Getenv(fakesVar), ",") {
		if who, behaviour, _ := strings.Cut(fake, "="); who == name {
			actAsNotifier(behaviour)
		}
	}
	os.Exit(m.Run())
}

func actAsNotifier(behaviour string) {
	line, err := json.Marshal(os.Args[1:])
	if err == nil {
		var record *os.File
		if record, err = os.OpenFile(os.Getenv(recordVar), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			_, _ = record.Write(append(line, '\n'))
			_ = record.Close()
		}
	}
	if behaviour != "ok" || err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

// fakes is a folder of fake programs and what they were run with.
type fakes struct {
	dir    string
	record string
}

// fakePrograms makes the fake programs behaviours names (e.g. "osascript=ok"). A name may be a
// path below the folder, as for Windows PowerShell.
func fakePrograms(t *testing.T, behaviours string) fakes {
	t.Helper()
	f := fakes{dir: t.TempDir()}
	f.record = filepath.Join(f.dir, "record")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var named []string
	for _, fake := range strings.Split(behaviours, ",") {
		path, behaviour, _ := strings.Cut(fake, "=")
		name := strings.TrimSuffix(path[strings.LastIndexAny(path, `/\`)+1:], ".exe")
		named = append(named, name+"="+behaviour)
		file := f.path(path)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		// A copy, never a hard link: Windows Server refuses to delete a link to a running program.
		b, err := os.ReadFile(self)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(fakesVar, strings.Join(named, ","))
	t.Setenv(recordVar, f.record)
	return f
}

// path is where the fake called name is; on Windows a program needs ".exe".
func (f fakes) path(name string) string {
	if runtime.GOOS == "windows" && !strings.HasSuffix(name, ".exe") {
		name += ".exe"
	}
	if strings.Contains(name, `\`) { // a Windows path, also where "\" is no separator
		return f.dir + `\` + name
	}
	return filepath.Join(f.dir, name)
}

// lookPath finds the fakes as programs on PATH.
func (f fakes) lookPath(name string) (string, error) {
	if _, err := os.Stat(f.path(name)); err != nil {
		return "", fs.ErrNotExist
	}
	return f.path(name), nil
}

// runs returns the arguments of each run of a fake, in order.
func (f fakes) runs(t *testing.T) [][]string {
	t.Helper()
	b, err := os.ReadFile(f.record)
	if err != nil {
		return nil
	}
	var runs [][]string
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var args []string
		if err := json.Unmarshal([]byte(line), &args); err != nil {
			t.Fatalf("the record holds %q: %v", line, err)
		}
		runs = append(runs, args)
	}
	return runs
}

// noPrograms is a machine with nothing on PATH.
func noPrograms(string) (string, error) { return "", fs.ErrNotExist }

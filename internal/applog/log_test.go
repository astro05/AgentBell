// SPDX-License-Identifier: MIT

package applog_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/applog"
)

// readLog returns the log file's content; "" when there is no file.
func readLog(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

func TestRecordFormat(t *testing.T) {
	t.Run("SPEC-001-AC-26 a record is one logfmt line with the typed keys only", func(t *testing.T) {
		state := filepath.Join(t.TempDir(), "José Núñez", "state")
		log := applog.Open(state)
		if want := filepath.Join(state, "agentbell.log"); log.Path() != want {
			t.Fatalf("the log is at %q; want %q", log.Path(), want)
		}

		log.Write(applog.Record{Level: applog.Info, Cmd: "notify", Agent: "claude-code", Event: "done", Outcome: "handed-off", DurationMs: 14})
		log.Write(applog.Record{Level: applog.Error, Cmd: "alert", Outcome: "x\ny=1 secret", Code: "E_SOUND_FAILED"})
		log.Write(applog.Record{Level: applog.Warn, Cmd: "notify", Outcome: strings.Repeat("é", 300)})

		got := readLog(t, log.Path())
		lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
		if len(lines) != 3 || !strings.HasSuffix(got, "\n") {
			t.Fatalf("the log holds %d lines (%q); want 3, one per record", len(lines), got)
		}
		stamp := `time=\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z`
		for i, want := range []string{
			stamp + ` level=info cmd=notify agent=claude-code event=done outcome=handed-off code= duration_ms=14`,
			// The newline is replaced and the value quoted: "y=1 secret" can't pass for a key of its own.
			stamp + ` level=error cmd=alert agent= event= outcome="x\\ny=1 secret" code=E_SOUND_FAILED duration_ms=0`,
			// A value is cut to 200 bytes, at a whole character.
			stamp + ` level=warn cmd=notify agent= event= outcome=` + strings.Repeat("é", 100) + ` code= duration_ms=0`,
		} {
			if !regexp.MustCompile(`^` + want + `$`).MatchString(lines[i]) {
				t.Errorf("line %d:\n got %s\nwant %s", i+1, lines[i], want)
			}
		}

		// The API offers no other key: a Record is these fields and nothing else.
		var fields []string
		for i := range reflect.TypeFor[applog.Record]().NumField() {
			fields = append(fields, reflect.TypeFor[applog.Record]().Field(i).Name)
		}
		if want := "Level Cmd Agent Event Outcome Code DurationMs"; strings.Join(fields, " ") != want {
			t.Errorf("Record has the fields %q; want exactly %q", strings.Join(fields, " "), want)
		}
	})
}

func TestWritersAtOnce(t *testing.T) {
	t.Run("SPEC-001-AC-28 records of several processes never mix inside a line", func(t *testing.T) {
		state := t.TempDir()
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
		defer cancel()
		const writers = 4
		done := make(chan error, writers)
		for range writers {
			cmd := exec.CommandContext(ctx, self)
			cmd.Env = append(os.Environ(), writerVar+"="+state)
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			go func() { done <- cmd.Wait() }()
		}
		if err := os.WriteFile(filepath.Join(state, "go"), nil, 0o600); err != nil { // all at once
			t.Fatal(err)
		}
		for range writers {
			if err := <-done; err != nil {
				t.Fatalf("a writer process failed: %v", err)
			}
		}

		// 1,000 records of about 110 bytes stay under the cap, so none is lost to rotation.
		whole := regexp.MustCompile(`^time=\S+ level=info cmd=notify agent=writer-\d+ event=done outcome=handed-off code= duration_ms=\d+$`)
		lines := strings.Split(strings.TrimSuffix(readLog(t, filepath.Join(state, "agentbell.log")), "\n"), "\n")
		for _, line := range lines {
			if !whole.MatchString(line) {
				t.Fatalf("a line is not one whole record: %q", line)
			}
		}
		if len(lines) != writers*writerRecords {
			t.Errorf("the log holds %d records; want %d", len(lines), writers*writerRecords)
		}
		if _, err := os.Stat(filepath.Join(state, "agentbell.log.1")); err == nil {
			t.Error("the log was rotated; this test's records should fit in one file")
		}
	})
}

func TestProblem(t *testing.T) {
	// The Logger's part of this AC; `config list` and `doctor` come with their own tasks.
	t.Run("SPEC-001-AC-29 a log that can't be written says why and drops its records", func(t *testing.T) {
		record := applog.Record{Cmd: "notify", Outcome: "handed-off"}

		// A command that logs nothing leaves nothing behind: opening the Logger makes no folder.
		fresh := filepath.Join(t.TempDir(), "state")
		log := applog.Open(fresh)
		if _, err := os.Stat(fresh); !os.IsNotExist(err) {
			t.Errorf("after Open alone, the state folder exists (stat error: %v); want it made by the first record", err)
		}
		if log.Problem() != "" {
			t.Errorf("a state folder that can be made: Problem is %q; want none", log.Problem())
		}
		// Asking writes nothing either (doctor changes nothing, SPEC-Setup-001 INV-07).
		if _, err := os.Stat(fresh); !os.IsNotExist(err) {
			t.Errorf("after Problem, the state folder exists (stat error: %v); want nothing made", err)
		}
		log.Write(record)
		if got := readLog(t, log.Path()); strings.Count(got, "\n") != 1 {
			t.Errorf("a state folder that can be made: the log holds %q; want the one record", got)
		}

		// A regular file sits where the state folder should be.
		taken := filepath.Join(t.TempDir(), "state")
		if err := os.WriteFile(taken, []byte("in the way"), 0o600); err != nil {
			t.Fatal(err)
		}
		if problem := applog.Open(taken).Problem(); problem == "" {
			t.Error("a file in the state folder's place, asked before any record: Problem is empty; want a reason")
		}
		log = applog.Open(taken)
		log.Write(record)
		if log.Problem() == "" || readLog(t, taken) != "in the way" {
			t.Errorf("a file in the state folder's place: Problem is %q, the file holds %q; want a reason, and the file untouched", log.Problem(), readLog(t, taken))
		}

		// The state folder is there, but the log file can't be opened: a folder has its name.
		state := t.TempDir()
		if err := os.Mkdir(filepath.Join(state, "agentbell.log"), 0o700); err != nil {
			t.Fatal(err)
		}
		if log := applog.Open(state); log.Problem() == "" {
			t.Error("a log file that can't be opened, asked before any record: Problem is empty; want a reason")
		}
		log = applog.Open(state)
		log.Write(record)
		if log.Problem() == "" {
			t.Error("a log file that can't be opened, asked after a record: Problem is empty; want a reason")
		}

		// No state folder at all (EC-21).
		log = applog.Open("")
		log.Write(record)
		if log.Problem() == "" || log.Path() != "" {
			t.Errorf("an unknown state folder: Problem is %q, Path %q; want a reason and no path", log.Problem(), log.Path())
		}
	})
}

func TestRotation(t *testing.T) {
	t.Run("SPEC-001-AC-27 a full log becomes agentbell.log.1 and a new one starts", func(t *testing.T) {
		state := t.TempDir()
		log := applog.Open(state)
		previous := strings.Repeat("p", 262_099) + "\n" // 262,100 bytes: 44 short of 256 KiB
		if err := os.WriteFile(log.Path(), []byte(previous), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(log.Path()+".1", []byte("an older log\n"), 0o600); err != nil {
			t.Fatal(err)
		}

		log.Write(applog.Record{Cmd: "notify", Agent: "claude-code", Event: "done", Outcome: "handed-off"}) // about 100 bytes

		if got := readLog(t, log.Path()+".1"); got != previous {
			t.Errorf("agentbell.log.1 holds %d bytes; want the previous log, %d bytes", len(got), len(previous))
		}
		got := readLog(t, log.Path())
		if strings.Count(got, "\n") != 1 || !strings.Contains(got, " cmd=notify agent=claude-code event=done outcome=handed-off ") {
			t.Errorf("agentbell.log holds %d bytes in %d lines; want only the new record", len(got), strings.Count(got, "\n"))
		}
		files, err := os.ReadDir(state)
		if err != nil {
			t.Fatal(err)
		}
		if len(files) != 2 {
			t.Errorf("the state folder holds %d files; want agentbell.log and agentbell.log.1 only", len(files))
		}
	})
}

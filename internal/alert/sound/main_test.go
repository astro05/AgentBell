// SPDX-License-Identifier: MIT

package sound_test

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The test binary doubles as the fake players: copied under a player's name, with that name
// listed in fakesVar, it acts as the player instead of running tests.
const (
	fakesVar  = "AGENTBELL_TEST_FAKE_PLAYERS" // e.g. "pw-play=fail,paplay=ok"
	recordVar = "AGENTBELL_TEST_RECORD"       // the file each fake appends "<name> <last argument>" to
	beatsVar  = "AGENTBELL_TEST_BEATS"        // the folder a hanging fake writes its heartbeat file into
)

func TestMain(m *testing.M) {
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	for _, fake := range strings.Split(os.Getenv(fakesVar), ",") {
		if who, behaviour, _ := strings.Cut(fake, "="); who == name {
			actAsPlayer(name, behaviour)
		}
	}
	os.Exit(m.Run())
}

func actAsPlayer(name, behaviour string) {
	if behaviour == "warm" { // fakePlayers' first run of a fresh copy: nothing recorded
		os.Exit(0)
	}
	if behaviour == "hang-child" {
		beatForever(name + "-child")
	}
	record, err := os.OpenFile(os.Getenv(recordVar), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		fmt.Fprintln(record, name, os.Args[len(os.Args)-1])
		record.Close()
	}
	switch behaviour {
	case "ok":
		os.Exit(0)
	case "hang": // starts a child, then both live until killed
		child := exec.Command(os.Args[0], os.Args[1:]...)
		child.Env = append(os.Environ(), fakesVar+"="+name+"=hang-child")
		if runtime.GOOS != "windows" {
			// A shell loop starts in milliseconds; another copy of this race-built test binary can
			// take longer than the player's whole 3.2 s on a busy runner, and be killed before its
			// first beat. The beat goes through a temp file, so a reader never sees it half written.
			child = exec.Command("/bin/sh", "-c", `f="$1"; n=1; while [ "$n" -lt 1500 ]; do `+
				`printf %s "$n" > "$f.tmp" && mv -f "$f.tmp" "$f"; n=$((n + 1)); sleep 0.02; done`,
				"sh", filepath.Join(os.Getenv(beatsVar), name+"-child"))
		}
		if err := child.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		beatForever(name)
	default: // "fail"
		os.Exit(1)
	}
}

// beatForever rewrites <beats>/<name> with a growing counter every 20 ms: a sign of life a test
// can read without asking the OS about process IDs. "Forever" ends after 30 s, so a helper that a
// broken kill leaves behind doesn't stay on the machine.
func beatForever(name string) {
	for n := 1; n < 1500; n++ {
		_ = os.WriteFile(filepath.Join(os.Getenv(beatsVar), name), []byte(strconv.Itoa(n)), 0o644)
		time.Sleep(20 * time.Millisecond)
	}
}

// beat reads a fake's heartbeat counter; "" when it never wrote one.
func beat(beats, name string) string {
	b, _ := os.ReadFile(filepath.Join(beats, name))
	return string(b)
}

// fakePlayers puts a fake pw-play, paplay and aplay into a new folder, makes them behave as
// behaviours says (e.g. "pw-play=fail,paplay=ok"), and returns the lookPath that finds them and
// a function that reads which ones ran, in order, as "<name> <last argument>" lines.
func fakePlayers(t *testing.T, behaviours string) (lookPath func(string) (string, error), ran func() []string) {
	t.Helper()
	dir := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pw-play", "paplay", "aplay"} {
		if runtime.GOOS == "windows" {
			// A copy, never a hard link: Windows (Server, as on CI) refuses to delete a link to a
			// program that is running, here this test binary, and the temp folder can't be removed.
			copyFile(t, self, filepath.Join(dir, name+".exe"))
			continue
		}
		if err := os.Link(self, filepath.Join(dir, name)); err != nil {
			copyFile(t, self, filepath.Join(dir, name)) // the temp folder is on another volume
		}
	}
	// Run each fake once before any test times it: the first start of a program the system has
	// never seen (a virus scan on Windows, a cold file cache anywhere) can take seconds on a busy
	// runner, and a test's clock would count it as the player's time.
	for _, name := range []string{"pw-play", "paplay", "aplay"} {
		path := filepath.Join(dir, name)
		if runtime.GOOS == "windows" {
			path += ".exe"
		}
		warm := exec.Command(path)
		warm.Env = append(os.Environ(), fakesVar+"="+name+"=warm")
		if err := warm.Run(); err != nil {
			t.Fatalf("the fake %s can't run: %v", name, err)
		}
	}
	record := filepath.Join(dir, "record")
	t.Setenv(fakesVar, behaviours)
	t.Setenv(recordVar, record)

	lookPath = func(name string) (string, error) {
		path := filepath.Join(dir, name)
		if runtime.GOOS == "windows" {
			path += ".exe"
		}
		if _, err := os.Stat(path); err != nil {
			return "", err
		}
		return path, nil
	}
	ran = func() []string {
		b, err := os.ReadFile(record)
		if err != nil {
			return nil
		}
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	return lookPath, ran
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

// linuxWithEveryServer is a Linux machine where PipeWire, PulseAudio and an ALSA device all
// exist, so Select offers every player that lookPath finds.
func linuxWithEveryServer(lookPath func(string) (string, error)) (goos string, wsl bool, getenv func(string) string,
	look func(string) (string, error), stat func(string) (fs.FileInfo, error), glob func(string) ([]string, error)) {
	getenv = func(name string) string {
		if name == "PIPEWIRE_REMOTE" || name == "PULSE_SERVER" {
			return "set"
		}
		return ""
	}
	stat = func(string) (fs.FileInfo, error) { return nil, fs.ErrNotExist }
	glob = func(string) ([]string, error) { return []string{"/dev/snd/pcmC0D0p"}, nil }
	return "linux", false, getenv, lookPath, stat, glob
}

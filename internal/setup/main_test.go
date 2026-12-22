// SPDX-License-Identifier: MIT

package setup_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/platform"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

// The test binary also plays a second `agentbell setup` that runs at the same moment as another
// (SPEC-Setup-001 EC-10): two processes, as it is in real life.
const (
	helperVar = "AGENTBELL_TEST_HELPER"
	homeVar   = "AGENTBELL_TEST_HOME"
	meetVar   = "AGENTBELL_TEST_MEET"   // a folder in which the two tell that they are ready, and are told to go on
	configVar = "AGENTBELL_TEST_CONFIG" // the box's config file
)

// How long one of the two waits for the other before it gives up.
const meetWait = 30 * time.Second

func TestMain(m *testing.M) {
	if os.Getenv(helperVar) == "setup" {
		// Each of the two plans its change, says so, and waits for the test: both then write on
		// the same plan, which is what two setups at the same moment are.
		meet := os.Getenv(meetVar)
		planned := &afterPlan{Fake: fakeJSON(), do: func() {
			_ = os.WriteFile(filepath.Join(meet, "ready-"+strconv.Itoa(os.Getpid())), nil, 0o600)
			for waited := time.Duration(0); waited < meetWait; waited += 5 * time.Millisecond {
				if _, err := os.Stat(filepath.Join(meet, "go")); err == nil {
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
		}}
		b := box{home: os.Getenv(homeVar), fakes: []setup.Integration{planned}, config: os.Getenv(configVar)}
		got := b.exec(nil, "setup", "--agents", "fake-json", "--yes")
		fmt.Printf("%d\n%s%s", got.exit, got.stdout, got.stderr)
		// Closed here, not left to the exit: a test binary built with -race sleeps before it exits.
		_ = os.Stdout.Close()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// The fake Agents of these tests.
func fakeJSON() *setuptest.Fake {
	return &setuptest.Fake{ID: "fake-json", Name: "Fake JSON", Format: edit.FormatJSON, Argv: true, File: ".fake-json/settings.json"}
}

func fakeLine() *setuptest.Fake {
	return &setuptest.Fake{ID: "fake-line", Name: "Fake Line", Format: edit.FormatJSON, File: ".fake-line/settings.json"}
}

// box is the machine of one test: a home folder with Agents' files, the Agents that AgentBell
// knows, and where the agentbell program is.
type box struct {
	home   string
	fakes  []setup.Integration
	exe    string // the running program; "": <home>/bin/agentbell, which the box makes
	onPath bool   // agentbell is found on PATH
	// goos is the OS the Hook command is built for; "": windows, whose shell-line Hooks call
	// agentbell by name, as every OS did before D29.
	goos   string
	purged *int // counts calls of RemoveAppRegistration
	// tray, when not nil, gets a line for each call of StopTray, RemoveAutostart and
	// RemoveAppRegistration, with whether the state folder was still there; stopErr and
	// autostartErr are what the first two return.
	tray                  *[]string
	stopErr, autostartErr error
	// A person at a terminal that reads lines (TerminalLine), who types answer; none when "".
	answer string
	// What stdout is: a terminal of width columns, showing colour when color. 0, false: no terminal.
	width int
	color bool
	// config is the config file (AGENTBELL_CONFIG). newBox writes it, so a setup is not the First
	// setup; a test of the First setup removes it.
	config string
	// turnOnTray is Deps.TurnOnTray; nil: setup doesn't offer the Tray.
	turnOnTray func(ctx context.Context, env cli.Env) error
	// turnOnPhone is Deps.TurnOnPhone; nil: setup leaves Phone alerts alone.
	turnOnPhone func(env cli.Env) error
}

// ran is what one command did, as far as anyone outside can tell.
type ran struct {
	exit           int
	stdout, stderr string
	log            []string // the log's records, without their time and duration
}

// newBox makes a home folder in which each of the fakes is installed.
func newBox(t *testing.T, fakes ...setup.Integration) box {
	t.Helper()
	b := box{home: t.TempDir(), fakes: fakes, config: filepath.Join(t.TempDir(), "config.json")}
	if err := os.WriteFile(b.config, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, in := range fakes {
		if f, ok := in.(*setuptest.Fake); ok {
			b.write(t, f.File, nil)
		}
	}
	return b
}

// path is where the box has the file name, given below home with slashes.
func (b box) path(name string) string { return filepath.Join(b.home, filepath.FromSlash(name)) }

// write puts content into a file of the box, making its folders; nil makes the folders only.
func (b box) write(t *testing.T, name string, content []byte) {
	t.Helper()
	path := b.path(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if content == nil {
		return
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

// read is the content of a file of the box; nil when there is no such file.
func (b box) read(t *testing.T, name string) []byte {
	t.Helper()
	content, err := os.ReadFile(b.path(name))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// program is the path of the running agentbell; the box's own one is made on the way.
func (b box) program() string {
	if b.exe != "" {
		return b.exe
	}
	exe := filepath.Join(b.home, "bin", "agentbell")
	if _, err := os.Stat(exe); err != nil {
		_ = os.MkdirAll(filepath.Dir(exe), 0o700)
		_ = os.WriteFile(exe, nil, 0o755)
	}
	return exe
}

// system is the System of the box, as an Integration sees it outside a command.
func (b box) system() setup.System {
	return setup.NewSystem(runtime.GOOS, b.home, func(string) string { return "" }, func(context.Context, []string) string { return "" })
}

// run runs `agentbell <args>` in the box.
func (b box) run(t *testing.T, args ...string) ran {
	t.Helper()
	return b.exec(nil, args...)
}

// exec runs `agentbell <args>` in the box; wrap, when not nil, stands between the command and its
// stdout.
func (b box) exec(wrap func(io.Writer) io.Writer, args ...string) ran {
	exe := b.program()
	s := setup.New(setup.Deps{
		Integrations: b.fakes,
		System: func(env cli.Env) setup.System {
			sys := setup.NewSystem(runtime.GOOS, b.home, env.Getenv, func(context.Context, []string) string { return "1.0" })
			sys.LookPath = func(name string) (string, error) {
				if name == "agentbell" && b.onPath {
					return exe, nil
				}
				return "", fs.ErrNotExist
			}
			return sys
		},
		Hook: func(_ cli.Env, sys setup.System) setup.HookCommand {
			goos := b.goos
			if goos == "" {
				goos = "windows"
			}
			return setup.NewHookCommand(goos, exe, sys.LookPath, setup.SameFile)
		},
		RemoveAppRegistration: func() error {
			if b.purged != nil {
				*b.purged++
			}
			b.trayCall("RemoveAppRegistration")
			return nil
		},
		StopTray: func(context.Context, cli.Env) error {
			b.trayCall("StopTray")
			return b.stopErr
		},
		RemoveAutostart: func(cli.Env) error {
			b.trayCall("RemoveAutostart")
			return b.autostartErr
		},
		TurnOnTray:  b.turnOnTray,
		TurnOnPhone: b.turnOnPhone,
	})
	var got ran
	var stdout, stderr bytes.Buffer
	var out io.Writer = &stdout
	if wrap != nil {
		out = wrap(out)
	}
	state := filepath.Join(b.home, "state")
	terminal := platform.TerminalNone
	if b.answer != "" {
		terminal = platform.TerminalLine
	}
	got.exit = cli.Run(context.Background(), append(s.Commands(), cli.Doctor(s.DoctorSection)), args, cli.Env{
		Terminal: terminal,
		Stdin:    strings.NewReader(b.answer),
		Stdout:   out,
		Console: func(w io.Writer) (int, bool) {
			if w == out {
				return b.width, b.color
			}
			return 0, false
		},
		Stderr: &stderr,
		Getenv: func(name string) string {
			switch name {
			case "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_CONFIG_HOME", "LOCALAPPDATA", "APPDATA":
				return state
			case "AGENTBELL_CONFIG":
				return b.config
			}
			return ""
		},
	})
	got.stdout, got.stderr = stdout.String(), stderr.String()
	if content, err := os.ReadFile(filepath.Join(state, "agentbell", "agentbell.log")); err == nil {
		for _, line := range strings.Split(strings.TrimSuffix(string(content), "\n"), "\n") {
			_, record, _ := strings.Cut(line, " ") // without the time
			record, _, _ = strings.Cut(record, " duration_ms=")
			got.log = append(got.log, record)
		}
	}
	return got
}

// trayCall records a call of the purge's Deps, and whether the state folder was there then.
func (b box) trayCall(name string) {
	if b.tray == nil {
		return
	}
	_, err := os.Stat(filepath.Join(b.home, "state", "agentbell"))
	*b.tray = append(*b.tray, fmt.Sprintf("%s state=%v", name, err == nil))
}

// blockWrites makes every write of AgentBell to the file name fail, its backup included: folders
// have the names of the temporary files.
func (b box) blockWrites(t *testing.T, name string) {
	t.Helper()
	for _, file := range []string{b.path(name), b.path(name) + edit.BackupSuffix} {
		if err := os.Mkdir(file+".agentbell-tmp-"+strconv.Itoa(os.Getpid()), 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

// files lists what the folder of the file name holds, folders left out.
func (b box) files(t *testing.T, name string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(b.path(name)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names
}

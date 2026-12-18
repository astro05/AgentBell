// SPDX-License-Identifier: MIT

// Package vscode is AgentBell's helper extension for VS Code (SPEC-Tray-001 D22): VS Code has
// no command that shows a terminal by its process, but an extension can, through
// vscode.window.terminals. The extension, a few lines of JavaScript, is made here as a .vsix,
// installed and removed with VS Code's own command line, and asked through files in a folder
// of AgentBell's.
package vscode

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ID is the extension's identifier, publisher.name; Version its version.
const (
	ID      = "agentbell.agentbell-go"
	Version = "1.1.0"
)

// Program is VS Code's command line.
const Program = "code"

//go:embed extension.js.tmpl
var extensionJS string

// Dir is the folder the extension watches, below AgentBell's state folder.
func Dir(state string) string { return filepath.Join(state, "vscode") }

// ExtensionsDir is where VS Code keeps its extensions: VSCODE_EXTENSIONS, else
// ~/.vscode/extensions.
func ExtensionsDir(getenv func(string) string, home string) string {
	if dir := getenv("VSCODE_EXTENSIONS"); dir != "" {
		return dir
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".vscode", "extensions")
}

// Installed says whether the extension is installed in extensions, VS Code's extensions folder.
func Installed(extensions string) bool { return InstalledVersion(extensions) != "" }

// InstalledVersion is the newest version of the extension installed in extensions; "" for
// none. VS Code keeps the folder of a version it replaced until it restarts, listed in the
// folder's .obsolete; those don't count.
func InstalledVersion(extensions string) string {
	if extensions == "" {
		return ""
	}
	var obsolete map[string]bool
	if b, err := os.ReadFile(filepath.Join(extensions, ".obsolete")); err == nil {
		_ = json.Unmarshal(b, &obsolete)
	}
	found, _ := filepath.Glob(filepath.Join(extensions, ID+"-*"))
	newest := ""
	for _, f := range found {
		if fi, err := os.Stat(f); err != nil || !fi.IsDir() || obsolete[filepath.Base(f)] {
			continue
		}
		if v := strings.TrimPrefix(filepath.Base(f), ID+"-"); Older(newest, v) {
			newest = v
		}
	}
	return newest
}

// Older says whether version a is older than b; "" is older than any version.
func Older(a, b string) bool {
	if a == "" || b == "" {
		return a == "" && b != ""
	}
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var na, nb int
		if i < len(pa) {
			na, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			nb, _ = strconv.Atoi(pb[i])
		}
		if na != nb {
			return na < nb
		}
	}
	return false
}

// ClaudeSession is Claude Code's session id of its process pid: Claude Code keeps one file per
// running process, <CLAUDE_CONFIG_DIR, else ~/.claude>/sessions/<pid>.json. "" when there is
// none, or it is another process's.
func ClaudeSession(getenv func(string) string, home string, pid int) string {
	dir := getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		if home == "" {
			return ""
		}
		dir = filepath.Join(home, ".claude")
	}
	b, err := os.ReadFile(filepath.Join(dir, "sessions", strconv.Itoa(pid)+".json"))
	if err != nil {
		return ""
	}
	var f struct {
		PID       int    `json:"pid"`
		SessionID string `json:"sessionId"`
	}
	if json.Unmarshal(b, &f) != nil || f.PID != pid || !sessionID.MatchString(f.SessionID) {
		return ""
	}
	return f.SessionID
}

// sessionID is Claude Code's session id: a UUID.
var sessionID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// VSIX is the extension's package, watching dir.
func VSIX(dir string) []byte {
	quoted, _ := json.Marshal(dir)
	files := []struct{ name, body string }{
		{"[Content_Types].xml", contentTypes},
		{"extension.vsixmanifest", manifest},
		{"extension/package.json", packageJSON},
		{"extension/extension.js", strings.Replace(extensionJS, "AGENTBELL_DIR", string(quoted), 1)},
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, f := range files {
		w, err := z.Create(f.name)
		if err == nil {
			_, err = w.Write([]byte(f.body))
		}
		if err != nil {
			panic(err) // writes to memory
		}
	}
	if err := z.Close(); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// Run runs a program to its end; a non-zero exit is an error.
type Run func(ctx context.Context, argv []string) ([]byte, error)

// Install writes the package into cache and has VS Code install it.
func Install(ctx context.Context, run Run, cache, state string) error {
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return err
	}
	file := filepath.Join(cache, "agentbell-go.vsix")
	if err := os.WriteFile(file, VSIX(Dir(state)), 0o600); err != nil {
		return err
	}
	_, err := run(ctx, []string{Program, "--install-extension", file, "--force"})
	return err
}

// Uninstall has VS Code remove the extension.
func Uninstall(ctx context.Context, run Run) error {
	_, err := run(ctx, []string{Program, "--uninstall-extension", ID})
	return err
}

// Answer is what the window that showed the Agent says about itself.
type Answer struct {
	// Shown is what the window showed: "terminal", "claude" (Claude Code's panel), or "" when
	// the window is the Agent's but couldn't show it. Helper 1.0.0 doesn't say: its answers
	// name a terminal, which it showed.
	Shown    string `json:"shown"`
	Terminal string `json:"terminal"` // the terminal's name in its tab
	Window   string `json:"window"`   // the window's workspace name
	Folder   string `json:"folder"`   // its first folder; "" for none
}

// ErrNoAnswer is Ask's error when no window has the Agent within the wait.
var ErrNoAnswer = errors.New("no VS Code window has this Agent")

// Request is what Go to asks the windows for.
type Request struct {
	PIDs []int // the Agent's chain: a terminal's shell, or the extension host of Claude Code's panel
	// ClaudeSession is Claude Code's session id of the Agent; "" when it isn't Claude Code or
	// isn't known.
	ClaudeSession string
}

// Ask asks every VS Code window, through dir, to show the Agent of r: the terminal whose shell
// is one of its pids, else Claude Code's panel of its session in the window whose extension host
// is one of its pids. It waits up to wait for the window that does.
func Ask(ctx context.Context, dir string, r Request, wait time.Duration) (Answer, error) {
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	id := hex.EncodeToString(raw[:])
	body, _ := json.Marshal(struct {
		ID            string `json:"id"`
		PIDs          []int  `json:"pids"`
		At            int64  `json:"at"`
		ClaudeSession string `json:"claudeSession,omitempty"`
	}{id, r.PIDs, time.Now().UnixMilli(), r.ClaudeSession})
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Answer{}, err
	}
	clean(dir)
	req := filepath.Join(dir, "go-"+id+".json")
	done := filepath.Join(dir, "done-"+id+".json")
	// Written whole, then renamed, so a window never reads half a request.
	if err := os.WriteFile(req+".tmp", body, 0o600); err != nil {
		return Answer{}, err
	}
	if err := os.Rename(req+".tmp", req); err != nil {
		_ = os.Remove(req + ".tmp")
		return Answer{}, err
	}
	defer func() { _ = os.Remove(req); _ = os.Remove(done) }()
	end := time.Now().Add(wait)
	for {
		if b, err := os.ReadFile(done); err == nil {
			var a Answer
			if json.Unmarshal(b, &a) == nil {
				if a.Shown == "" && a.Terminal != "" {
					a.Shown = "terminal" // helper 1.0.0
				}
				return a, nil
			}
		}
		if !time.Now().Before(end) {
			return Answer{}, ErrNoAnswer
		}
		select {
		case <-ctx.Done():
			return Answer{}, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// clean removes the requests and answers left over from asks that ended a minute ago or more: an
// answer that came after its ask gave up.
func clean(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "go-") && !strings.HasPrefix(name, "done-") {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) >= time.Minute {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

const contentTypes = `<?xml version="1.0" encoding="utf-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension=".json" ContentType="application/json"/><Default Extension=".js" ContentType="application/javascript"/><Default Extension=".vsixmanifest" ContentType="text/xml"/></Types>
`

const manifest = `<?xml version="1.0" encoding="utf-8"?>
<PackageManifest Version="2.0.0" xmlns="http://schemas.microsoft.com/developer/vsx-schema/2011" xmlns:d="http://schemas.microsoft.com/developer/vsx-schema-design/2011">
  <Metadata>
    <Identity Language="en-US" Id="agentbell-go" Version="` + Version + `" Publisher="agentbell"/>
    <DisplayName>AgentBell Go to</DisplayName>
    <Description xml:space="preserve">Lets AgentBell bring an Agent's terminal tab to the front.</Description>
    <Properties>
      <Property Id="Microsoft.VisualStudio.Code.Engine" Value="^1.60.0"/>
      <Property Id="Microsoft.VisualStudio.Code.ExtensionKind" Value="ui"/>
    </Properties>
  </Metadata>
  <Installation><InstallationTarget Id="Microsoft.VisualStudio.Code"/></Installation>
  <Dependencies/>
  <Assets><Asset Type="Microsoft.VisualStudio.Code.Manifest" Path="extension/package.json" Addressable="true"/></Assets>
</PackageManifest>
`

const packageJSON = `{
  "name": "agentbell-go",
  "publisher": "agentbell",
  "displayName": "AgentBell Go to",
  "description": "Lets AgentBell bring an Agent's terminal tab to the front.",
  "version": "` + Version + `",
  "license": "MIT",
  "engines": { "vscode": "^1.60.0" },
  "extensionKind": ["ui"],
  "activationEvents": ["onStartupFinished"],
  "main": "./extension.js"
}
`

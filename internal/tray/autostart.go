// SPDX-License-Identifier: MIT

package tray

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/astro05/AgentBell/internal/cli"
)

// autostart is the entry that starts the Tray at login (D13).
type autostart interface {
	set(exe string) error // writes the entry; the same entry again changes nothing
	remove() error        // removes the entry; none is no error
	exists() bool
}

// The names of the entries of D13.
const (
	runValue     = "AgentBell"
	launchAgent  = "io.github.astro05.agentbell.tray"
	desktopEntry = "agentbell-tray.desktop"
)

// autostartFor is the autostart entry of goos for the user env describes.
func autostartFor(goos string, env cli.Env) autostart {
	home := env.Getenv("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	switch goos {
	case "windows":
		return registryRun{key: runKey}
	case "darwin":
		return fileEntry{path: filepath.Join(home, "Library", "LaunchAgents", launchAgent+".plist"), content: plist}
	}
	config := env.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		config = filepath.Join(home, ".config")
	}
	return fileEntry{path: filepath.Join(config, "autostart", desktopEntry), content: desktopFile}
}

// RemoveAutostart removes the autostart entry of D13; nil when there is none.
func RemoveAutostart(env cli.Env) error {
	return autostartError(autostartFor(runtime.GOOS, env).remove())
}

// AutostartError is an entry that can't be written or removed (E_AUTOSTART_WRITE).
type AutostartError struct{ Err error }

func (e *AutostartError) Error() string { return "the login entry can't be changed: " + e.Err.Error() }
func (e *AutostartError) Unwrap() error { return e.Err }

func autostartError(err error) error {
	if err == nil {
		return nil
	}
	return &AutostartError{Err: err}
}

// fileEntry is an entry that is a file: the LaunchAgent (macOS), the .desktop file (Linux).
type fileEntry struct {
	path    string
	content func(exe string) string
}

func (f fileEntry) set(exe string) error {
	want := []byte(f.content(exe))
	if got, err := os.ReadFile(f.path); err == nil && bytes.Equal(got, want) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		return err
	}
	tmp := f.path + ".tmp"
	if err := os.WriteFile(tmp, want, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, f.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (f fileEntry) remove() error {
	if err := os.Remove(f.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (f fileEntry) exists() bool {
	_, err := os.Stat(f.path)
	return err == nil
}

// plist is the LaunchAgent: RunAtLoad, no KeepAlive.
func plist(exe string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + launchAgent + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + html.EscapeString(exe) + `</string>
		<string>tray</string>
		<string>--foreground</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
</dict>
</plist>
`
}

// desktopFile is the autostart .desktop file; Exec quotes the path as the spec of desktop files
// asks.
func desktopFile(exe string) string {
	quoted := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", "$", `\\$`).Replace(exe)
	return fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=AgentBell
Comment=Shows your AI coding agents at a glance
Exec="%s" tray --foreground
Terminal=false
X-GNOME-Autostart-enabled=true
`, quoted)
}

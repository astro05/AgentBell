// SPDX-License-Identifier: MIT

package tray

import (
	"errors"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// runKey is the registry key whose values Windows runs at login (D13); tests use another.
var runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// commandLine is how the Run value starts the Tray (D13): Windows' console host, headless, runs
// "<exe>" tray --foreground. Started by itself at login, a console program gets a console window
// of its own, and closing that window ends the Tray.
func commandLine(exe string) string {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return bareCommandLine(exe)
	}
	return `"` + filepath.Join(system, "conhost.exe") + `" --headless ` + bareCommandLine(exe)
}

// bareCommandLine is the Run value up to 0.20.1, which opened a console window at login.
func bareCommandLine(exe string) string { return `"` + exe + `" tray --foreground` }

// registryRun is the Run value AgentBell under HKCU.
type registryRun struct{ key string }

func (r registryRun) set(exe string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, r.key, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close() //nolint:errcheck // a key only read or set here
	want := commandLine(exe)
	if got, _, err := k.GetStringValue(runValue); err == nil && got == want {
		return nil
	}
	return k.SetStringValue(runValue, want)
}

// repair rewrites the Run value of 0.20.1 and before for exe as commandLine writes it now, so
// the next login opens no window. Any other value, and none, is left as it is.
func (r registryRun) repair(exe string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, r.key, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close() //nolint:errcheck // a key only read or set here
	if got, _, err := k.GetStringValue(runValue); err == nil && strings.EqualFold(got, bareCommandLine(exe)) {
		_ = k.SetStringValue(runValue, commandLine(exe))
	}
}

func (r registryRun) remove() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, r.key, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close() //nolint:errcheck // a key only read or set here
	if err := k.DeleteValue(runValue); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

func (r registryRun) exists() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, r.key, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close() //nolint:errcheck // a key only read or set here
	_, _, err = k.GetStringValue(runValue)
	return err == nil
}

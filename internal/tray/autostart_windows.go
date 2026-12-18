// SPDX-License-Identifier: MIT

package tray

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

// runKey is the registry key whose values Windows runs at login (D13); tests use another.
var runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// commandLine is how the Run value starts the Tray: "<exe>" tray --foreground.
func commandLine(exe string) string { return `"` + exe + `" tray --foreground` }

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

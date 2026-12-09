// SPDX-License-Identifier: MIT

//go:build !linux

package desktop

// busNotifier is the D-Bus notifier, which only Linux has. Select doesn't ask for it elsewhere,
// except in a test of Linux's rules that runs on another OS.
func busNotifier(string, string) Notifier { return unsupported{name: "D-Bus"} }

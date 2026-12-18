// SPDX-License-Identifier: MIT

//go:build !windows

package desktop

// toastNotifier is the Windows toast, which only Windows has. Select doesn't ask for it
// elsewhere, except in a test of Windows' rules that runs on another OS.
func toastNotifier() Notifier { return unsupported{name: "toast"} }

// RemoveAppRegistration deletes the app ID that Desktop notifications registered on Windows.
// There is none on other OSes.
func RemoveAppRegistration() error { return nil }

// clickable is n without a click action: only Windows' toasts have one.
func clickable(n Notification) Notification { return withoutSession(n) }

// SchemeState is the state of the agentbell: URL scheme, for doctor: "" on OSes without one.
func SchemeState() string { return "" }

// AppIDState is the state of the toast app ID, for doctor: "" on OSes without one.
func AppIDState() string { return "" }

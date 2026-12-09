// SPDX-License-Identifier: MIT

//go:build !windows

package platform

// Documents is "" outside Windows: there the Documents folder is found from the user's files
// (XDG user-dirs on Linux, ~/Documents on macOS).
func Documents(string) string { return "" }

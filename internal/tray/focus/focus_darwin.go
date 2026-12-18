// SPDX-License-Identifier: MIT

package focus

// nativeCalls are the calls of this OS: on macOS every method runs a program.
type nativeCalls struct{}

func (nativeCalls) consoleWindow([]int) error     { return errNotHere }
func (nativeCalls) appWindow(string, []int) error { return errNotHere }
func (nativeCalls) konsole(string, string) error  { return errNotHere }

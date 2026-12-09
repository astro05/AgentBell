// SPDX-License-Identifier: MIT

package edit

import "testing"

// OnRenameWait puts wait in the place of the pause between two tries of a rename until the test
// ends, so that a test decides what happens between the tries and needs no clock.
func OnRenameWait(t *testing.T, wait func()) {
	t.Helper()
	old := pause
	pause = wait
	t.Cleanup(func() { pause = old })
}

// FailRename makes every rename of Apply fail with err until the test ends: the moment after the
// temporary file is written.
func FailRename(t *testing.T, err error) {
	t.Helper()
	old := rename
	rename = func(string, string) error { return err }
	t.Cleanup(func() { rename = old })
}

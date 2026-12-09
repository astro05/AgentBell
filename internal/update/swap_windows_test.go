// SPDX-License-Identifier: MIT

package update_test

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestSwap(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-32 a new binary that can't be moved in puts the old one back", func(t *testing.T) {
		t.Setenv(fakeVar, "1.3.0")
		in := newInstall(t)
		renames := 0
		rename := func(oldpath, newpath string) error {
			renames++
			if strings.HasSuffix(oldpath, ".new") {
				return errors.New("injected: the new binary can't be moved in")
			}
			return os.Rename(oldpath, newpath)
		}
		got := run(t, serve(t, goodRelease(t, "v1.3.0")), in, runOpts{rename: rename}, "--yes")
		if !got.failedWith("E_SWAP") {
			t.Errorf("exit %d, stderr %q; want E_SWAP", got.exit, got.stderr)
		}
		if renames != 3 {
			t.Errorf("%d renames; want 3: the old one aside, the new one in (failing), the old one back", renames)
		}
		if why := in.untouched(); why != "" {
			t.Error(why)
		}
	})
}

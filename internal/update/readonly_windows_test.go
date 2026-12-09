// SPDX-License-Identifier: MIT

package update_test

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

// readOnly takes away the right to make files in dir, until the test ends: an access-control
// entry that denies it to everyone (the well-known SID S-1-1-0), set with Windows' own icacls.
func readOnly(t *testing.T, dir string) {
	t.Helper()
	const everyone = "*S-1-1-0"
	icacls := func(args ...string) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, "icacls", append([]string{dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("icacls %v: %v\n%s", args, err, out)
		}
	}
	icacls("/deny", everyone+":(WD)") // WD on a folder: add a file
	t.Cleanup(func() { icacls("/remove:d", everyone) })
}

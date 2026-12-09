// SPDX-License-Identifier: MIT

package platform_test

import (
	"io/fs"
	"testing"

	"github.com/astro05/AgentBell/internal/platform"
)

func TestIsWSL(t *testing.T) {
	t.Run("SPEC-001-AC-37 WSL is told by the kernel release or by WSL_DISTRO_NAME", func(t *testing.T) {
		for _, c := range []struct {
			release, distro string
			want            bool
		}{
			{release: "5.15.153.1-microsoft-standard-WSL2\n", want: true},
			{release: "4.4.0-19041-Microsoft\n", want: true},
			{release: "6.8.0-45-generic\n", want: false},
			{release: "6.8.0-45-generic\n", distro: "Ubuntu", want: true},
		} {
			readFile := func(name string) ([]byte, error) {
				if name != "/proc/sys/kernel/osrelease" {
					t.Errorf("IsWSL reads %q", name)
					return nil, fs.ErrNotExist
				}
				return []byte(c.release), nil
			}
			getenv := func(name string) string {
				if name == "WSL_DISTRO_NAME" {
					return c.distro
				}
				return ""
			}
			if got := platform.IsWSL(readFile, getenv); got != c.want {
				t.Errorf("IsWSL with release %q and WSL_DISTRO_NAME %q = %v; want %v", c.release, c.distro, got, c.want)
			}
		}
		// Not a Linux at all: no such file, no variable.
		noFile := func(string) ([]byte, error) { return nil, fs.ErrNotExist }
		if platform.IsWSL(noFile, func(string) string { return "" }) {
			t.Error("IsWSL without the file and the variable = true; want false")
		}
	})
}

// SPDX-License-Identifier: MIT

package setup

import "testing"

func TestWrappedAgent(t *testing.T) {
	for _, tc := range []struct{ command, goos, want string }{
		{"My Tool.exe", "windows", "my-tool"},
		{`C:\Tools\My Tool.EXE`, "windows", "my-tool"},
		{`C:\Tools\build.cmd`, "windows", "build"},
		{"./My_Tool", "linux", "my-tool"},
		{"/usr/local/bin/aider", "darwin", "aider"},
		{"python3.11", "linux", "python3-11"},
		{"tool.exe", "linux", "tool-exe"},
		{".exe", "windows", "exe"},
		{"___", "linux", "run"},
		{"Ünïcode", "linux", "n-code"},
	} {
		if got := wrappedAgent(tc.command, tc.goos); got != tc.want {
			t.Errorf("wrappedAgent(%q, %s) = %q; want %q", tc.command, tc.goos, got, tc.want)
		}
	}
}

// SPDX-License-Identifier: MIT

package main

import (
	"runtime/debug"
	"testing"
)

func TestBuildVersion(t *testing.T) {
	t.Run("a stamped version wins; go install of a release reports that release; other builds report none", func(t *testing.T) {
		module := func(v string) func() (*debug.BuildInfo, bool) {
			return func() (*debug.BuildInfo, bool) { return &debug.BuildInfo{Main: debug.Module{Version: v}}, true }
		}
		for _, c := range []struct {
			stamped string
			read    func() (*debug.BuildInfo, bool)
			want    string
		}{
			{"1.2.3", module("v9.9.9"), "1.2.3"},
			{"", module("v1.2.3"), "1.2.3"},
			{"", module("v1.3.0-rc.1"), "1.3.0-rc.1"},
			{"", module("(devel)"), ""},
			{"", module("v0.0.0-20261209120824-777e9ffbc086"), ""},
			{"", module("v1.2.4-0.20261209120824-777e9ffbc086"), ""},
			{"", module("v0.0.0-20261209120824-777e9ffbc086+dirty"), ""},
			{"", func() (*debug.BuildInfo, bool) { return nil, false }, ""},
		} {
			if got := buildVersion(c.stamped, c.read); got != c.want {
				v := "none"
				if info, ok := c.read(); ok {
					v = info.Main.Version
				}
				t.Errorf("buildVersion(%q, %s) = %q; want %q", c.stamped, v, got, c.want)
			}
		}
	})
}

// SPDX-License-Identifier: MIT

package main

import (
	"regexp"
	"runtime/debug"
	"strings"
)

var (
	// releaseTag is a module version that is a release: v1.2.3 or v1.2.3-rc.1.
	releaseTag = regexp.MustCompile(`^v\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)
	// pseudoVersion ends the versions Go makes up for a commit (v0.0.0-20261209120824-777e9ffbc086).
	pseudoVersion = regexp.MustCompile(`\d{14}-[0-9a-f]{12}$`)
)

// buildVersion is the version this binary reports: the one a release build was stamped with
// (-X main.version), or else the release that `go install …@v1.2.3` built, which Go records in
// the binary (SPEC-Distribution-001 AC-07). Local builds have neither: "" prints as "dev".
func buildVersion(stamped string, read func() (*debug.BuildInfo, bool)) string {
	if stamped != "" {
		return stamped
	}
	info, ok := read()
	if !ok || !releaseTag.MatchString(info.Main.Version) || pseudoVersion.MatchString(info.Main.Version) {
		return ""
	}
	return strings.TrimPrefix(info.Main.Version, "v")
}

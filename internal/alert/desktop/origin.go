// SPDX-License-Identifier: MIT

package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
)

// Origin is where an Alert came from, as its notification's title names it (SPEC-Alert-001
// §3.1 "Origin"): the project and the terminal app. "" for either means none.
type Origin struct{ Project, Terminal string }

// maxProject is how many characters of a project's name a title shows (D16): a long name must
// not push the Event off the end of the title.
const maxProject = 40

// Project returns the project of an Agent's working folder: its last element, made safe to show
// as a Message is, and cut short. A root (/, C:\, \\server\share) has none, and neither has a
// name with nothing left to read.
func Project(folder string) string {
	folder = filepath.Clean(folder)
	if isRoot(folder) {
		return ""
	}
	return cut(clean(filepath.Base(folder)), maxProject)
}

// Place returns the place of an Agent's working folder: the first 8 hex characters of the
// SHA-256 of its cleaned path, so that two projects of the same name stay apart in the
// replacement key without the state folder ever holding a folder's name (REQ-Alert-001 Q-01).
// "" when the folder has no project.
func Place(folder string) string {
	if Project(folder) == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(filepath.Clean(folder)))
	return hex.EncodeToString(sum[:])[:8]
}

// isRoot reports whether a cleaned folder is the root of its volume: nothing but a separator,
// or nothing at all, follows the volume name.
func isRoot(folder string) bool {
	rest := folder[len(filepath.VolumeName(folder)):]
	return rest == "" || rest == string(filepath.Separator) || rest == "/" || rest == "."
}

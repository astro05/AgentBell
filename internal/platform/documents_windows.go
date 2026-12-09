// SPDX-License-Identifier: MIT

package platform

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// Documents is the Documents folder Windows names for the user whose home folder is home
// (FOLDERID_Documents), which may be redirected, e.g. to OneDrive; "" when Windows doesn't say,
// or when home isn't this user's profile folder (a test's HOME), so nothing outside home is used.
func Documents(home string) string {
	profile, err := windows.KnownFolderPath(windows.FOLDERID_Profile, 0)
	if err != nil || home == "" || !strings.EqualFold(filepath.Clean(profile), filepath.Clean(home)) {
		return ""
	}
	documents, err := windows.KnownFolderPath(windows.FOLDERID_Documents, 0)
	if err != nil {
		return ""
	}
	return documents
}

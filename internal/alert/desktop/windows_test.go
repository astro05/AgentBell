// SPDX-License-Identifier: MIT

package desktop_test

import "testing"

// The Windows parts are in toast_windows_test.go; on the other OSes there is only the promise
// that nothing happens (toast_other_test.go).
func TestWindowsToast(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-33 a toast registers the app ID once, and Windows PowerShell stands in when it fails", toastFallsBack)
	t.Run("SPEC-Alert-001-AC-34 RemoveAppRegistration takes the app ID out of the registry, and is safe to repeat", removesRegistration)
}

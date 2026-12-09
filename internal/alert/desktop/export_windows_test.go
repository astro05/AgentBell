// SPDX-License-Identifier: MIT

package desktop

// The seams of the Windows toast, for this package's tests (SPEC-Alert-001 §5, entry point E4).

// NewToast returns the toast notifier for an app ID of the test's own, with send in place of
// the call into Windows.
func NewToast(appID string, send func(appID, xml string) error) Notifier {
	return newToast(appID, send)
}

// RemoveRegistration is RemoveAppRegistration for another app ID.
func RemoveRegistration(appID string) error { return removeRegistration(appID) }

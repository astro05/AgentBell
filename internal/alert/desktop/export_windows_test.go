// SPDX-License-Identifier: MIT

package desktop

// The seams of the Windows toast, for this package's tests (SPEC-Alert-001 §5, entry point E4).

// NewToast returns the toast notifier for an app ID of the test's own, with send in place of
// the call into Windows.
func NewToast(appID string, send func(appID, xml string) error) Notifier {
	return newToast(appID, send)
}

// RemoveRegistration is RemoveAppRegistration for another app ID, without the URL scheme.
func RemoveRegistration(appID string) error { return removeRegistration(appID) }

// SetScheme registers the agentbell: URL scheme under key instead, with exe as the program, for
// one test; the returned function puts the real ones back.
func SetScheme(key string, exe func() (string, error)) func() {
	k, e := schemeKey, executable
	schemeKey, executable = key, exe
	return func() { schemeKey, executable = k, e }
}

// RemoveAll is RemoveAppRegistration for another app ID and the scheme of SetScheme.
func RemoveAll(appID string) error { return removeAll(appID) }

// SetActivatorKey registers the activator's class under key instead, for one test ("": none can
// be registered); the returned function puts the real one back.
func SetActivatorKey(key string) func() {
	k := classKey
	classKey = key
	return func() { classKey = k }
}

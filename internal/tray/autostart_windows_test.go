// SPDX-License-Identifier: MIT

package tray

import (
	"testing"

	"golang.org/x/sys/windows/registry"
)

// readRunValue is the AgentBell value of key under HKCU; the key goes when the test ends.
func readRunValue(t *testing.T, key string) string {
	t.Helper()
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, key)
		_ = registry.DeleteKey(registry.CURRENT_USER, `Software\AgentBell-test`)
	})
	k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	v, _, err := k.GetStringValue(runValue)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

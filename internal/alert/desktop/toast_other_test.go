// SPDX-License-Identifier: MIT

//go:build !windows

package desktop_test

import (
	"testing"

	"github.com/astro05/AgentBell/internal/alert/desktop"
)

func toastFallsBack(t *testing.T) { t.Skip("Windows only") }

func removesRegistration(t *testing.T) {
	for range 2 {
		if err := desktop.RemoveAppRegistration(); err != nil {
			t.Errorf("RemoveAppRegistration: %v; want nil: there is no registry here", err)
		}
	}
}

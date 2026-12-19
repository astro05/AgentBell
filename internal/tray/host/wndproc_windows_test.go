// SPDX-License-Identifier: MIT

package host

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestWndProc(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-47 the window procedure reads the message as the 32-bit value it is", func(t *testing.T) {
		const junk = 0x7ff6_0000_0000 // what the upper half of the register may hold
		const stripHwnd = 0x1234      // no real window: the strip's branch needs no call to Windows
		old := current
		t.Cleanup(func() { current = old })
		current = &winHost{strip: strip{hwnd: windows.HWND(stripHwnd)}}
		for _, m := range []uintptr{wmMouseActivate, junk | wmMouseActivate} {
			if r := wndProc(stripHwnd, m, 0, 0); r != maNoActivate {
				t.Errorf("WM_MOUSEACTIVATE %#x on the strip: %d; want %d (no activation)", m, r, maNoActivate)
			}
		}
	})
}

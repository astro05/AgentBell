// SPDX-License-Identifier: MIT

package alert

// ringBell reports that no terminal bell was rung. On Windows a player is always usable
// (PlaySound, with the system beep behind it), so the bell never has to stand in.
func ringBell() bool { return false }

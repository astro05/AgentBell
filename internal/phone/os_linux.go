// SPDX-License-Identifier: MIT

package phone

import (
	"context"

	"github.com/astro05/AgentBell/internal/cli"
)

// osDialog is the window of Linux: zenity, kdialog or a terminal (D10).
func osDialog(cli.Env) (Dialog, error) { return newLinuxDialog(osRunner()) }

// osCopy puts text on the clipboard with the desktop's program: wl-copy on Wayland, else xclip
// or xsel.
func osCopy(ctx context.Context, text string) error {
	return copyWith(ctx, osRunner(), text,
		[]string{"wl-copy"},
		[]string{"xclip", "-selection", "clipboard"},
		[]string{"xsel", "--clipboard", "--input"},
	)
}

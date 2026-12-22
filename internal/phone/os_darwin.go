// SPDX-License-Identifier: MIT

package phone

import (
	"context"

	"github.com/astro05/AgentBell/internal/cli"
)

// osDialog is the window of macOS: osascript's display dialog (D10).
func osDialog(cli.Env) (Dialog, error) { return newMacDialog(osRunner()) }

// osCopy puts text on the clipboard with pbcopy.
func osCopy(ctx context.Context, text string) error {
	return copyWith(ctx, osRunner(), text, []string{"pbcopy"})
}

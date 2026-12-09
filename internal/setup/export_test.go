// SPDX-License-Identifier: MIT

package setup

import "context"

// SetupItems are the items of setup's picker for ins, as the command shows them.
func SetupItems(ctx context.Context, sys System, hook HookCommand, ins []Integration) []PickItem {
	return setupItems(look(ctx, sys, hook, ins))
}

// UninstallItems are the items of uninstall's picker for ins, as the command shows them.
func UninstallItems(ctx context.Context, sys System, hook HookCommand, ins []Integration) []PickItem {
	return uninstallItems(look(ctx, sys, hook, ins))
}

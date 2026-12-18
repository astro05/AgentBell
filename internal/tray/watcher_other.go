// SPDX-License-Identifier: MIT

//go:build !linux

package tray

// watcherPresent is Linux's question; elsewhere the tray needs no watcher.
func watcherPresent() bool { return false }

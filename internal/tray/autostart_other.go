// SPDX-License-Identifier: MIT

//go:build !windows

package tray

import "errors"

// runKey is the Windows registry key of D13: not used on this OS.
var runKey = ""

// registryRun is the Windows entry; on this OS there is no registry.
type registryRun struct{ key string }

var errNoRegistry = errors.New("there is no registry on this OS")

func (registryRun) set(string) error { return errNoRegistry }
func (registryRun) remove() error    { return nil }
func (registryRun) exists() bool     { return false }
func (registryRun) repair(string)    {}

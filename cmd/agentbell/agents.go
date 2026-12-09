// SPDX-License-Identifier: MIT

//go:build !e2efake

package main

import (
	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/integrations"
	"github.com/astro05/AgentBell/internal/setup"
)

// agents returns the Agents this program knows.
func agents() []setup.Integration { return integrations.All() }

// removeAppRegistration is what `uninstall --purge` undoes besides AgentBell's own files.
func removeAppRegistration() error { return alert.RemoveAppRegistration() }

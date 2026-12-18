// SPDX-License-Identifier: MIT

package alert

import (
	"time"

	"github.com/astro05/AgentBell/internal/platform"
)

// The seams of an Alerter, for the tests of this package (SPEC-Alert-001 §5, entry point E2).

// SetStart replaces the function that starts the background alert process.
func (a *Alerter) SetStart(start func(argv, environ []string) error) { a.start = start }

// SetBell replaces the terminal bell.
func (a *Alerter) SetBell(bell func() bool) { a.bell = bell }

// SetDeadline replaces how long the background alert process may run.
func (a *Alerter) SetDeadline(d time.Duration) { a.deadline = d }

// SetAncestors replaces the process table's reader (the Focus target).
func (a *Alerter) SetAncestors(f func(pid, max int) ([]platform.Proc, error)) { a.ancestors = f }

// AlertDeadline is how long it may run outside tests.
const AlertDeadline = alertDeadline

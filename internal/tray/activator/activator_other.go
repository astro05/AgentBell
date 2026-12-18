// SPDX-License-Identifier: MIT

//go:build !windows

// Package activator takes the clicks on AgentBell's Windows notifications straight from Windows
// (SPEC-Tray-001 D24). Elsewhere a notification's click reaches the Tray by other means, and
// Serve says so.
package activator

import "errors"

// ErrServing is Serve's error while another Serve runs in this process.
var ErrServing = errors.New("the notification activator is already served")

// ErrUnsupported is Serve's error on an OS without Windows' notification activator.
var ErrUnsupported = errors.New("notification activation is Windows-only")

// Serve is Windows-only: here it always fails with ErrUnsupported.
func Serve(func(args string)) (stop func(), err error) { return nil, ErrUnsupported }

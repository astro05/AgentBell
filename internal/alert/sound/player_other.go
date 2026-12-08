// SPDX-License-Identifier: MIT

//go:build !windows

package sound

import (
	"context"
	"errors"
)

// systemPlayer is Windows' in-process player; this binary was built for another OS, so it can
// only be named (Select reports what a Windows machine would use).
func systemPlayer() Player { return unsupported{name: "PlaySound"} }

// unsupported is a player of another OS than the one this binary was built for.
type unsupported struct{ name string }

func (u unsupported) Name() string { return u.name }

func (u unsupported) Play(context.Context, Sound) error { return errors.ErrUnsupported }

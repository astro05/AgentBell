// SPDX-License-Identifier: MIT

package phone

import (
	"context"
	"time"
)

// The seams of this package, for its tests (SPEC-Alert-002 §5, entry points E2, E3 and E5).

// SetWait replaces how long a send may take.
func (p *Phone) SetWait(d time.Duration) { p.wait = d }

// RealDo is the HTTP request of this OS.
var RealDo = do

// Runner is the machine as the dialogs of macOS and Linux see it.
type Runner struct {
	Run      func(ctx context.Context, argv []string, stdin string, environ []string) (stdout string, exit int, err error)
	LookPath func(name string) (string, error)
	Start    func(argv []string) error
	Exe      string
}

func (r Runner) sys() runner {
	return runner{run: r.Run, lookPath: r.LookPath, start: r.Start, exe: r.Exe}
}

// NewMacDialog is the window of macOS on r.
func NewMacDialog(r Runner) (Dialog, error) { return newMacDialog(r.sys()) }

// NewLinuxDialog is the window of Linux on r.
func NewLinuxDialog(r Runner) (Dialog, error) { return newLinuxDialog(r.sys()) }

// CopyWith puts text on the clipboard of r with the first of tools it has.
func CopyWith(ctx context.Context, r Runner, text string, tools ...[]string) error {
	return copyWith(ctx, r.sys(), text, tools...)
}

// NameVar is the variable osascript gets the Channel name in.
const NameVar = nameVar

// The scripts osascript gets.
const (
	MacScript  = macScript
	MacConfirm = macConfirm
)

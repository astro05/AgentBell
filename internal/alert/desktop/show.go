// SPDX-License-Identifier: MIT

package desktop

import (
	"context"
	"errors"
	"fmt"

	"github.com/astro05/AgentBell/internal/platform"
)

// CodeNotifier says that no notifier showed the Desktop notification: each usable one failed, or
// there was none (SPEC-Alert-001 §4.2).
const CodeNotifier = "E_NOTIFIER"

// Result is what showing a Notification came to. Outcome and Code go into the log as they are.
type Result struct {
	Outcome  string // "notification-shown:<notifier>" or "notification-failed"
	Notifier string // the notifier that showed it; "" when none did
	Code     string // "" when shown, else CodeNotifier or platform.CodeDeadline
	Err      error  // why, when not shown
}

const outcomeFailed = "notification-failed"

// Show shows n with the first of notifiers that can, trying them in order. When ctx ends, the
// next one is not tried: there is no time left for it.
func Show(ctx context.Context, notifiers []Notifier, n Notification) Result {
	var failures []error
	for _, notifier := range notifiers {
		name := notifier.Name()
		var err error
		if v, ok := notifier.(via); ok {
			var by string
			if by, err = v.showVia(ctx, n); err == nil {
				name = by
			}
		} else {
			err = notifier.Show(ctx, n)
		}
		if err == nil {
			return Result{Outcome: "notification-shown:" + name, Notifier: name}
		}
		err = fmt.Errorf("%s: %w", notifier.Name(), err)
		if ctx.Err() != nil {
			return Result{Outcome: outcomeFailed, Code: platform.CodeDeadline, Err: err}
		}
		failures = append(failures, err)
	}
	if len(failures) == 0 {
		return Result{Outcome: outcomeFailed, Code: CodeNotifier, Err: errors.New("no usable notifier on this machine")}
	}
	return Result{Outcome: outcomeFailed, Code: CodeNotifier, Err: errors.Join(failures...)}
}

// via is a notifier that may hand a notification on to another program, and names the one that
// showed it: the D-Bus notifier hands it to the running Tray (D25).
type via interface {
	showVia(ctx context.Context, n Notification) (string, error)
}

// unsupported stands in for a notifier that this OS doesn't have.
type unsupported struct{ name string }

func (u unsupported) Name() string { return u.name }

func (u unsupported) Show(context.Context, Notification) error { return errors.ErrUnsupported }

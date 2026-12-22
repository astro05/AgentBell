// SPDX-License-Identifier: MIT

package phone

import (
	"context"
	"errors"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/config"
)

// CodeWindow is the code of a machine where no window can be shown (§4.2).
const CodeWindow = "E_PHONE_WINDOW"

// Dialog is the window of one OS (D9): it shows the Channel name with the steps and three
// buttons, and asks one yes/no question.
type Dialog interface {
	// Show shows text, the name and, when not "", a note about what just happened, and blocks
	// until the user picks. A window that is closed gives ActionClose.
	Show(text, name, note string) (Action, error)
	Confirm(question string) (bool, error)
}

// Action is what the user picked in the window.
type Action string

// The actions.
const (
	ActionCopy  Action = "copy"
	ActionNew   Action = "new"
	ActionClose Action = "close"
)

// The window's words.
const (
	WindowTitle = "AgentBell: Phone alerts"
	ButtonCopy  = "Copy"
	ButtonNew   = "New name…"
	ButtonClose = "Close"

	noteCopied    = "Copied."
	noteNotCopied = "The name could not be copied; select it and copy it by hand."
	noteSubscribe = textSubscribe
	noteTestSent  = "A test alert was sent to this name."
)

// errNoDialog is what an OS's dialog gives when this machine can show none.
var errNoDialog = errors.New("phone: no dialog can be shown here")

// noWindow is the failure of a machine, or a moment, in which the window can't be shown.
func noWindow() error {
	return &cli.Error{
		Code:    CodeWindow,
		Exit:    exitFailure,
		Message: "no window can be shown here; run '" + commandShow + "' in a terminal",
	}
}

// copyWait is how long putting the name on the clipboard may take.
const copyWait = 2 * time.Second

// copy puts text on the clipboard, within copyWait.
func (p *Phone) copy(ctx context.Context, text string) error {
	ctx, cancel := context.WithTimeout(ctx, copyWait)
	defer cancel()
	return p.deps.Copy(ctx, text)
}

// window is `agentbell phone window [--on]`: the small window the Tray opens (D9, D11). It
// prints nothing. on turns Phone alerts on and sends the test alert first.
func (p *Phone) window(ctx context.Context, env cli.Env, on bool) error {
	dialog, err := p.deps.Dialog(env)
	if err != nil {
		return noWindow()
	}
	name, err := p.ensureChannel(env)
	if err != nil {
		return err
	}
	note := ""
	if on {
		if err := set(env, config.PhoneEnabledKey, valueTrue); err != nil {
			return err
		}
		note = noteTestSent
		if failed := p.send(ctx, env, name, Test, "", ""); failed != nil {
			note = "The test alert could not be sent (" + failed.code + ")."
		}
	}
	text := Steps(env.Config.Phone.Server)
	for {
		action, err := dialog.Show(text, name, note)
		if err != nil {
			// A window the user closed is ActionClose (EC-13); this one could not be shown.
			return noWindow()
		}
		switch action {
		case ActionCopy:
			note = noteCopied
			if err := p.copy(ctx, name); err != nil {
				note = noteNotCopied
			}
		case ActionNew:
			sure, err := dialog.Confirm(askRegenerate)
			if err != nil {
				return noWindow()
			}
			note = ""
			if sure {
				fresh, err := p.regenerate(env, name)
				if err != nil {
					return err
				}
				name, note = fresh, noteSubscribe
			}
		default:
			return nil
		}
	}
}

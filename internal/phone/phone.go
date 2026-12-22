// SPDX-License-Identifier: MIT

// Package phone sends Phone alerts: a short message to the user's Channel name on an ntfy
// server, which the ntfy app shows on their phone (SPEC-Alert-002). It holds the Channel name's
// rule, the message, the sender, the `phone` command, the doctor's Phone section and the small
// window the Tray opens. With internal/update it is the only package that reaches the network,
// and only once the user turned Phone alerts on (DEC-004).
package phone

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/config"
)

// Deps is what cmd/agentbell hands Phone; tests give their own. A nil field gets the real one.
type Deps struct {
	MAC    func() []byte        // the machine's MAC address; nil when none can be read (D3)
	Random func(p []byte) error // fills p from crypto/rand
	// Do sends one HTTP request and returns the status of the answer (D5).
	Do func(ctx context.Context, method, url string, body []byte, agent string) (status int, err error)
	// Dialog is the window of this OS (D10); an error when none can be shown here.
	Dialog func(env cli.Env) (Dialog, error)
	Copy   func(ctx context.Context, text string) error // puts text on the clipboard
}

// Phone holds the Phone alerts' commands and sender.
type Phone struct {
	deps Deps

	wait time.Duration // how long a send may take; a seam for tests
}

// New returns a Phone that uses d.
func New(d Deps) *Phone {
	if d.MAC == nil {
		d.MAC = machineMAC
	}
	if d.Random == nil {
		d.Random = func(p []byte) error { _, err := rand.Read(p); return err }
	}
	if d.Do == nil {
		d.Do = do
	}
	if d.Dialog == nil {
		d.Dialog = osDialog
	}
	if d.Copy == nil {
		d.Copy = osCopy
	}
	return &Phone{deps: d, wait: sendWait}
}

// Commands returns the command Phone alerts add: phone.
func (p *Phone) Commands() []cli.Command { return []cli.Command{p.command()} }

// newChannel makes a Channel name from this machine's MAC address, fresh random bytes and now.
func (p *Phone) newChannel(now time.Time) (string, error) {
	random := make([]byte, randomLength)
	if err := p.deps.Random(random); err != nil {
		return "", err
	}
	return NewChannel(p.deps.MAC(), random, now), nil
}

// ensureChannel returns the Channel name of env's config, making and storing one the first time
// it is needed (D2). A name is never returned that isn't stored.
func (p *Phone) ensureChannel(env cli.Env) (string, error) {
	if name := env.Config.Phone.Channel; name != "" {
		return name, nil
	}
	name, err := p.newChannel(env.Now())
	if err != nil {
		return "", err
	}
	return name, set(env, config.PhoneChannelKey, name)
}

// TurnOn turns Phone alerts on, with a Channel name made now if there is none. It sends nothing and
// prints nothing: it is what the First setup does (SPEC-Setup-001 D28), where no phone is
// subscribed yet. `agentbell phone on` is the command, with its test alert.
func (p *Phone) TurnOn(env cli.Env) error {
	if _, err := p.ensureChannel(env); err != nil {
		return err
	}
	return set(env, config.PhoneEnabledKey, valueTrue)
}

// How often regenerate makes a name before it gives up on getting a different one.
const regenerateTries = 8

// regenerate stores a new Channel name that differs from old, and returns it.
func (p *Phone) regenerate(env cli.Env, old string) (string, error) {
	for range regenerateTries {
		name, err := p.newChannel(env.Now())
		if err != nil {
			return "", err
		}
		if name != old {
			return name, set(env, config.PhoneChannelKey, name)
		}
	}
	return "", errors.New("phone: every new Channel name equals the old one")
}

// set writes one setting, and gives a failure as the shell shows it.
func set(env cli.Env, key, value string) error {
	err := config.Set(env.Dirs.ConfigFile, key, value)
	var e *config.Error
	if errors.As(err, &e) {
		return &cli.Error{Code: e.Code, Exit: 1, Message: e.Message}
	}
	return err
}

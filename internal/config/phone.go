// SPDX-License-Identifier: MIT

package config

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/tailscale/hujson"
)

// PhoneSettings are the settings of Phone alerts (SPEC-001 D23, SPEC-Alert-002).
type PhoneSettings struct {
	Enabled     bool
	Channel     string // the Channel name in full; "" when there is none yet
	Events      struct{ Done, Waiting, Error bool }
	ShowProject bool
	Server      string // no trailing slash; "" when the file names one that can't be used
}

// DefaultPhoneServer is phone.server's default: the public ntfy server.
const DefaultPhoneServer = "https://ntfy.sh"

// The keys of Phone alerts.
const (
	keyPhone            = "phone"
	keyChannel          = "channel"
	keyShowProject      = "showProject"
	keyServer           = "server"
	keyPhoneOn          = keyPhone + "." + keyEnabled
	keyPhoneChannel     = keyPhone + "." + keyChannel
	keyPhoneEvents      = keyPhone + "." + keyEvents
	keyPhoneDone        = keyPhoneEvents + "." + keyDone
	keyPhoneWaiting     = keyPhoneEvents + "." + keyWaiting
	keyPhoneError       = keyPhoneEvents + "." + keyError
	keyPhoneShowProject = keyPhone + "." + keyShowProject
	keyPhoneServer      = keyPhone + "." + keyServer
)

// The keys of Phone alerts that outside packages write.
const (
	PhoneEnabledKey = keyPhoneOn
	PhoneChannelKey = keyPhoneChannel
)

// phoneKeys are the keys of Phone alerts, in the order they are listed.
var phoneKeys = []string{keyPhoneOn, keyPhoneChannel, keyPhoneDone, keyPhoneWaiting, keyPhoneError, keyPhoneShowProject, keyPhoneServer}

// phoneDefaults are the settings of Phone alerts on a machine with no config file: off, and when
// on, for the Events that need the user.
func phoneDefaults() PhoneSettings {
	p := PhoneSettings{ShowProject: true, Server: DefaultPhoneServer}
	p.Events.Waiting, p.Events.Error = true, true
	return p
}

// PhoneWants reports whether an Alert for event ("done", "waiting", "error") has a Phone alert:
// phone.enabled, a Channel name, a server that can be used, and phone.events.<event>. Any other
// event: false.
func (c Config) PhoneWants(event string) bool {
	if !c.Phone.Enabled || c.Phone.Channel == "" || c.Phone.Server == "" {
		return false
	}
	switch event {
	case keyDone:
		return c.Phone.Events.Done
	case keyWaiting:
		return c.Phone.Events.Waiting
	case keyError:
		return c.Phone.Events.Error
	}
	return false
}

// The mask, and what a Channel name of AgentBell's own shape looks like: "ab-" and three groups
// of four.
const (
	masked        = "••••"
	channelPrefix = "ab-"
	channelGroup  = 4
	// A name of another shape keeps this many characters, when it has more than twice as many.
	maskKeeps = 4
)

// MaskChannel is a Channel name as output that gets pasted shows it: "ab-7f3k-9q2x-w4m8" gives
// "ab-7f3k-••••-••••" (a name of AgentBell's shape keeps its prefix and first group); any other
// name keeps its first 4 characters before "••••", or is "••••" alone when it has 8 characters or
// fewer; "" stays "".
func MaskChannel(name string) string {
	if name == "" {
		return ""
	}
	if groups := strings.Split(name, "-"); len(groups) == 4 && groups[0]+"-" == channelPrefix &&
		len(groups[1]) == channelGroup && len(groups[2]) == channelGroup && len(groups[3]) == channelGroup {
		return channelPrefix + groups[1] + "-" + masked + "-" + masked
	}
	if len(name) <= 2*maskKeeps {
		return masked
	}
	return name[:maskKeeps] + masked
}

// The longest topic name an ntfy server takes.
const maxChannel = 64

// ValidChannel reports whether name fits ntfy's rule for a topic: 1 to 64 letters, digits,
// dashes and underscores.
func ValidChannel(name string) bool {
	if name == "" || len(name) > maxChannel {
		return false
	}
	for _, c := range []byte(name) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}

// phoneServer checks value as phone.server and returns it as it is stored, without a trailing
// slash: an http:// or https:// URL with a host and nothing after it.
func phoneServer(value string) (string, bool) {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", false
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return "", false
		}
	}
	return u.Scheme + "://" + u.Host, true
}

// What a phone.server and a phone.channel must be, for messages.
const (
	serverRule  = "an http:// or https:// address of an ntfy server, like " + DefaultPhoneServer + ", with nothing after the host"
	channelRule = "1 to 64 letters, digits, dashes and underscores"
)

// phone reads the "phone" object of the file.
func (l *loader) phone(v hujson.Value) {
	p := &l.config.Phone
	l.members(v, keyPhone, func(name string, v hujson.Value) {
		switch key := keyPhone + "." + name; name {
		case keyEnabled:
			l.bool(v, key, &p.Enabled)
		case keyShowProject:
			l.bool(v, key, &p.ShowProject)
		case keyChannel:
			if s, ok := text(v); ok && ValidChannel(s) {
				p.Channel = s
				l.config.fromFile[key] = true
			} else {
				l.problem(key, CodeValue, "must be "+channelRule+"; ignored")
			}
		case keyServer:
			s, ok := text(v)
			if ok {
				s, ok = phoneServer(s)
			}
			if !ok {
				// Not the default instead: the user chose another server than the public one,
				// and nothing may go to that one by mistake.
				p.Server = ""
				l.problem(key, CodeValue, "must be "+serverRule+"; no Phone alert is sent until it is")
				return
			}
			p.Server = s
			l.config.fromFile[key] = true
		case keyEvents:
			l.members(v, key, func(name string, v hujson.Value) {
				switch key := key + "." + name; name {
				case keyDone:
					l.bool(v, key, &p.Events.Done)
				case keyWaiting:
					l.bool(v, key, &p.Events.Waiting)
				case keyError:
					l.bool(v, key, &p.Events.Error)
				default:
					l.unknown(key)
				}
			})
		default:
			l.unknown(key)
		}
	})
}

// text reads v as a string.
func text(v hujson.Value) (string, bool) {
	lit, _ := v.Value.(hujson.Literal)
	if lit.Kind() != '"' {
		return "", false
	}
	return lit.String(), true
}

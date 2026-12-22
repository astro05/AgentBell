// SPDX-License-Identifier: MIT

package phone_test

import (
	"crypto/sha256"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/phone"
)

// The shape of a Channel name AgentBell makes (SPEC-Alert-002 INV-01).
var shape = regexp.MustCompile(`^ab-[a-hjkmnp-z2-9]{4}-[a-hjkmnp-z2-9]{4}-[a-hjkmnp-z2-9]{4}$`)

// The inputs of the worked examples: the MAC address 02:42:ac:11:00:02, the bytes 0x00..0x1f and
// 2026-12-22T10:00:00Z.
var (
	exampleMAC = []byte{0x02, 0x42, 0xac, 0x11, 0x00, 0x02}
	exampleAt  = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
)

func exampleRandom() []byte {
	random := make([]byte, 32)
	for i := range random {
		random[i] = byte(i)
	}
	return random
}

func TestNewChannel(t *testing.T) {
	t.Run("SPEC-Alert-002-AC-01 the worked example, and the shape of 1,000 names", func(t *testing.T) {
		// Worked out with Python's hashlib from the rule of D1, not by this code.
		if got := phone.NewChannel(exampleMAC, exampleRandom(), exampleAt); got != "ab-f2yg-szf2-txu5" {
			t.Errorf("NewChannel: %s; want ab-f2yg-szf2-txu5", got)
		}
		seen := map[string]bool{}
		for n := range 1000 {
			random := sha256.Sum256([]byte{byte(n), byte(n >> 8)})
			name := phone.NewChannel(exampleMAC, random[:], exampleAt)
			if !shape.MatchString(name) {
				t.Fatalf("name %d: %q doesn't match %s", n, name, shape)
			}
			seen[name] = true
		}
		if len(seen) != 1000 {
			t.Errorf("%d different names of 1000", len(seen))
		}
	})

	t.Run("SPEC-Alert-002-AC-02 no MAC address gives a name all the same", func(t *testing.T) {
		got := phone.NewChannel(nil, exampleRandom(), exampleAt)
		if got != "ab-8m94-rg6c-gqna" {
			t.Errorf("NewChannel without a MAC address: %s; want ab-8m94-rg6c-gqna", got)
		}
		if got == phone.NewChannel(exampleMAC, exampleRandom(), exampleAt) {
			t.Error("the name is the same with and without a MAC address")
		}

		m := &machine{noMAC: true}
		ran := m.run(t, "phone")
		if ran.exit != 0 || ran.stderr != "" {
			t.Fatalf("phone without a MAC address: exit %d, stderr %q", ran.exit, ran.stderr)
		}
		if name := m.setting(t, "phone.channel"); !shape.MatchString(name) {
			t.Errorf("stored name: %q", name)
		}
	})

	t.Run("SPEC-Alert-002-AC-03 the random bytes decide, and the MAC address doesn't show", func(t *testing.T) {
		other := exampleRandom()
		other[31]++
		a, b := phone.NewChannel(exampleMAC, exampleRandom(), exampleAt), phone.NewChannel(exampleMAC, other, exampleAt)
		if a == b {
			t.Errorf("two sets of random bytes gave the same name %s", a)
		}
		zero := make([]byte, 32)
		otherMAC := []byte{0x02, 0x42, 0xac, 0x11, 0x00, 0x03}
		c, d := phone.NewChannel(exampleMAC, zero, exampleAt), phone.NewChannel(otherMAC, zero, exampleAt)
		if c == d {
			t.Errorf("two MAC addresses gave the same name %s", c)
		}
		// An address whose hex digits are all letters of the alphabet, so that a name could hold
		// them: no three of them in a row show up, whatever the random bytes.
		letters := []byte{0xab, 0xcd, 0xef, 0xfe, 0xdc, 0xba}
		for n := range 200 {
			random := sha256.Sum256([]byte{byte(n)})
			plain := strings.ReplaceAll(phone.NewChannel(letters, random[:], exampleAt), "-", "")[2:]
			for _, digits := range []string{"abcdef", "fedcba", "abcd", "cdef", "fedc", "dcba"} {
				if strings.Contains(plain, digits) {
					t.Errorf("a name holds the MAC address's digits %s: %s", digits, plain)
				}
			}
		}
		for _, name := range []string{a, b, c, d} {
			plain := strings.ReplaceAll(name, "-", "")
			if strings.ContainsAny(plain[2:], "01loi") {
				t.Errorf("%s holds a character that is easy to misread", name)
			}
		}
	})
}

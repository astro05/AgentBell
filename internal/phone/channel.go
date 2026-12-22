// SPDX-License-Identifier: MIT

package phone

import (
	"crypto/sha256"
	"encoding/binary"
	"time"
)

// The Channel name's rule (SPEC-Alert-002 D1).
const (
	// alphabet is what a Channel name is written in: lowercase letters and digits that are easy
	// to read and type, so without 0 o 1 l i.
	alphabet = "abcdefghjkmnpqrstuvwxyz23456789"
	// channelLabel starts what is hashed, so that the hash is of no use anywhere else.
	channelLabel = "agentbell-channel-v1"
	prefix       = "ab-"
	groups       = 3
	groupLength  = 4
	// A hash byte from usable on would favour the alphabet's first letters: it is skipped.
	usable = 256 - 256%len(alphabet)
	// randomLength is how many random bytes a new name takes. They alone keep it secret.
	randomLength = 32
)

// NewChannel builds a Channel name such as "ab-7f3k-9q2x-w4m8" from the SHA-256 of mac (the
// machine's MAC address; nil when there is none), random (bytes of crypto/rand, at least 16)
// and at. The name shows none of the three.
func NewChannel(mac, random []byte, at time.Time) string {
	h := sha256.New()
	h.Write([]byte(channelLabel))
	h.Write([]byte{0})
	h.Write(mac)
	h.Write(random)
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(at.UnixNano())))
	sum := h.Sum(nil)

	name := []byte(prefix)
	for drawn := 0; drawn < groups*groupLength; {
		for _, b := range sum {
			if int(b) >= usable || drawn == groups*groupLength {
				continue
			}
			if drawn > 0 && drawn%groupLength == 0 {
				name = append(name, '-')
			}
			name = append(name, alphabet[int(b)%len(alphabet)])
			drawn++
		}
		next := sha256.Sum256(sum) // a hash with too few usable bytes: go on with its hash
		sum = next[:]
	}
	return string(name)
}

// The shortest hardware address that is a MAC address.
const macLength = 6

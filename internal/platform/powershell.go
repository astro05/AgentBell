// SPDX-License-Identifier: MIT

package platform

import (
	"encoding/base64"
	"encoding/binary"
	"unicode/utf16"
)

// PowerShellEncoded returns script as the value of PowerShell's -EncodedCommand: base64 of UTF-16,
// low byte first. The script then needs no quoting on any command line.
func PowerShellEncoded(script string) string {
	units := utf16.Encode([]rune(script))
	b := make([]byte, 0, 2*len(units))
	for _, u := range units {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return base64.StdEncoding.EncodeToString(b)
}

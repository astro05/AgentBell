// SPDX-License-Identifier: MIT

package config

import (
	"bytes"
	"fmt"

	"github.com/tailscale/hujson"
)

// document is a config file as it was read: JSON with comments and trailing commas, kept as a
// syntax tree that writes back every byte it was read from.
type document struct {
	bom   bool           // the file starts with a UTF-8 byte order mark
	value hujson.Value   // the whole file
	root  *hujson.Object // its top-level object; nil for a file that holds nothing
}

// syntaxError says why a config file can't be read as settings.
type syntaxError struct {
	line, column int // where reading stopped; 0 when the file is JSON, but not an object
}

func (e *syntaxError) Error() string {
	if e.line == 0 {
		return "its top level is not an object"
	}
	return fmt.Sprintf("line %d, column %d", e.line, e.column)
}

// The UTF-8 byte order mark some Windows editors put at the start of a file.
var byteOrderMark = []byte{0xEF, 0xBB, 0xBF}

// parse reads the text of a config file. An empty file, or one of white space only, is a
// document with no root.
func parse(text []byte) (document, error) {
	doc := document{bom: bytes.HasPrefix(text, byteOrderMark)}
	text = bytes.TrimPrefix(text, byteOrderMark)
	if len(bytes.TrimSpace(text)) == 0 {
		return doc, nil
	}
	value, err := hujson.Parse(text)
	if err != nil {
		// hujson's errors start with the position; the rest may quote the file, so it is dropped.
		var bad syntaxError
		if _, scanErr := fmt.Sscanf(err.Error(), "hujson: line %d, column %d:", &bad.line, &bad.column); scanErr != nil {
			bad.line, bad.column = 1, 1
		}
		return doc, &bad
	}
	root, ok := value.Value.(*hujson.Object)
	if !ok {
		return doc, &syntaxError{}
	}
	doc.value, doc.root = value, root
	return doc, nil
}

// name is the text of an object member's name.
func name(m hujson.ObjectMember) string {
	lit, _ := m.Name.Value.(hujson.Literal) // a name is always a string literal
	return lit.String()
}

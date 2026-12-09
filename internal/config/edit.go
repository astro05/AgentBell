// SPDX-License-Identifier: MIT

package config

import (
	"bytes"
	"fmt"
	"slices"
	"strings"

	"github.com/tailscale/hujson"
)

// How a file this package starts indents a setting, and how it indents one in a file whose own
// indentation can't be read from its first setting.
const defaultIndent = "  "

// set gives the setting at keys (a dotted key, split) the value lit, adding the objects on the
// way that the file doesn't have yet. It reports whether the file's text changed. Only the
// value's own bytes change, or the new member's are added (SPEC-001 INV-06).
func (d *document) set(keys []string, lit hujson.Literal) (changed bool, err error) {
	obj := d.root
	for i, key := range keys[:len(keys)-1] {
		m := member(obj, key)
		if m == nil {
			child := &hujson.Object{}
			if gap := d.insert(obj, key, child); lastBreak(gap) >= 0 {
				child.AfterExtra = hujson.Extra(gap) // its closing brace goes on a line of its own
			}
			obj = child
			continue
		}
		child, ok := m.Value.Value.(*hujson.Object)
		if !ok {
			return false, &Error{Code: CodeParse, Message: fmt.Sprintf(
				"%q in the config file is not an object { … }; fix or remove it", strings.Join(keys[:i+1], "."))}
		}
		obj = child
	}
	key := keys[len(keys)-1]
	m := member(obj, key)
	if m == nil {
		d.insert(obj, key, lit)
		return true, nil
	}
	if old, ok := m.Value.Value.(hujson.Literal); ok && old.Kind() == lit.Kind() && old.String() == lit.String() {
		return false, nil
	}
	m.Value.Value = lit
	return true, nil
}

// remove takes the setting at keys out of the file, and reports whether it was there.
func (d *document) remove(keys []string) (changed bool) {
	return removeIn(d.root, keys)
}

// removeIn takes the setting at keys out of obj. A name written twice goes twice, and so does
// a setting in each of two objects of one name: Load reads them all.
func removeIn(obj *hujson.Object, keys []string) (changed bool) {
	if len(keys) == 1 {
		for {
			i := index(obj, keys[0])
			if i < 0 {
				return changed
			}
			removeAt(obj, i)
			changed = true
		}
	}
	for i := range obj.Members {
		if name(obj.Members[i]) != keys[0] {
			continue
		}
		if child, ok := obj.Members[i].Value.Value.(*hujson.Object); ok && removeIn(child, keys[1:]) {
			changed = true
		}
	}
	return changed
}

// index is where obj holds the member called key, or -1. Of several, it is the last: the one
// whose value counts.
func index(obj *hujson.Object, key string) int {
	for i := len(obj.Members) - 1; i >= 0; i-- {
		if name(obj.Members[i]) == key {
			return i
		}
	}
	return -1
}

func member(obj *hujson.Object, key string) *hujson.ObjectMember {
	if i := index(obj, key); i >= 0 {
		return &obj.Members[i]
	}
	return nil
}

// insert adds the member key: value at the end of obj, set apart from the member before it the
// way obj's members already are, and returns that gap: the white space before the new member.
//
// In hujson's syntax tree, the text between two members (white space and comments) belongs to
// the later one (Name.BeforeExtra), and the text before the closing brace to the object
// (AfterExtra). A member's Value.AfterExtra is what stands before its comma; on the last member,
// nil means "no trailing comma".
func (d *document) insert(obj *hujson.Object, key string, value hujson.ValueTrimmed) (gap []byte) {
	// What follows the last member is split in two: a comment on that member's own line stays
	// with it, and the closing brace keeps its line break and indentation.
	head, tail := splitTail(obj.AfterExtra)
	afterColon := hujson.Extra(" ")
	trailingComma := false

	if n := len(obj.Members); n == 0 {
		switch {
		case lastBreak(tail) >= 0: // an empty object over several lines
			gap = append(slices.Clone(tail), d.indent()...)
		case len(head) == 0: // {} or { }
			gap = slices.Clone(tail)
		default: // { /* a comment */ }
			gap = []byte(" ")
		}
	} else {
		last := &obj.Members[n-1]
		gap = gapBefore(last)
		if space := last.Value.BeforeExtra; isSpace(space) && lastBreak(space) < 0 {
			afterColon = slices.Clone(space)
		}
		if lastBreak(tail) >= 0 && lastBreak(gap) < 0 {
			// The last member's line may end in a "//" comment: the new member needs a line of
			// its own, or it would become part of that comment.
			gap = append(slices.Clone(tail), d.indent()...)
		}
		trailingComma = last.Value.AfterExtra != nil
	}
	added := hujson.ObjectMember{
		Name:  hujson.Value{BeforeExtra: append(slices.Clone(head), gap...), Value: hujson.String(key)},
		Value: hujson.Value{BeforeExtra: afterColon, Value: value},
	}
	if trailingComma { // the file ends its objects with a comma: the new last member has it now
		added.Value.AfterExtra = hujson.Extra{}
	}
	obj.Members = append(obj.Members, added)
	obj.AfterExtra = tail
	return gap
}

// indent is one level of the file's own indentation, read from its first setting.
func (d *document) indent() string {
	if len(d.root.Members) > 0 {
		lead := d.root.Members[0].Name.BeforeExtra
		if at := lastBreak(lead); at >= 0 {
			if unit := bytes.TrimLeft(spaceAt(lead[at:]), "\r\n"); len(unit) > 0 {
				return string(unit)
			}
		}
	}
	return defaultIndent
}

// gapBefore is the white space that sets m apart from what stands before it: its line break and
// indentation, or the spaces between two members on one line.
func gapBefore(m *hujson.ObjectMember) []byte {
	lead := m.Name.BeforeExtra
	if at := lastBreak(lead); at >= 0 {
		return slices.Clone(spaceAt(lead[at:]))
	}
	if isSpace(lead) && len(lead) > 0 {
		return slices.Clone(lead)
	}
	if len(m.Value.BeforeExtra) > 0 { // {"a": 1}: a space after the colon, so one after a comma
		return []byte(" ")
	}
	return nil
}

// removeAt takes member i out of obj. A member that has its line to itself goes with the line,
// and with a comment at the line's end. Comments on the lines above it stay: they may be about
// more than this one setting.
func removeAt(obj *hujson.Object, i int) {
	n := len(obj.Members)
	trailingComma := obj.Members[n-1].Value.AfterExtra != nil
	before := obj.Members[i].Name.BeforeExtra
	after := obj.AfterExtra
	if i+1 < n {
		after = obj.Members[i+1].Name.BeforeExtra
	}

	lead, rest := before, after
	start := lastBreak(before)
	startsLine := start >= 0 && isSpace(before[start:])
	end := bytes.IndexAny(after, "\r\n")
	switch {
	// Its line to itself. A comment that starts on the line and goes on below it is not the
	// line's own: it stays, whole.
	case startsLine && end >= 0 && !opensComment(after[:end]):
		lead, rest = before[:start], after[end:]
	case i+1 < n: // the next member takes its place, behind the gap this one had
		rest = bytes.TrimLeft(after, " \t")
		if end == 0 { // unless that one starts a new line
			lead = bytes.TrimRight(before, " \t")
		}
	default: // the last one: what stood before it now ends the object
		lead = bytes.TrimRight(before, " \t")
	}
	joined := append(slices.Clone(lead), rest...)

	obj.Members = slices.Delete(obj.Members, i, i+1)
	if i < len(obj.Members) {
		obj.Members[i].Name.BeforeExtra = joined
		return
	}
	obj.AfterExtra = joined
	if len(obj.Members) == 0 {
		return
	}
	// The member that is last now ends the object as the removed one did: with a comma or
	// without. What stood between it and its comma now stands before the closing brace.
	last := &obj.Members[len(obj.Members)-1]
	switch {
	case trailingComma && last.Value.AfterExtra == nil:
		last.Value.AfterExtra = hujson.Extra{}
	case !trailingComma && last.Value.AfterExtra != nil:
		obj.AfterExtra = append(slices.Clone(last.Value.AfterExtra), obj.AfterExtra...)
		last.Value.AfterExtra = nil
	}
}

// opensComment reports whether line, the text up to a line break, ends inside a /* comment.
func opensComment(line []byte) bool {
	for {
		at := bytes.IndexByte(line, '/')
		if at < 0 || at+1 == len(line) {
			return false
		}
		switch line[at+1] {
		case '/':
			return false // the rest of the line is a comment that ends with it
		case '*':
			closed := bytes.Index(line[at+2:], []byte("*/"))
			if closed < 0 {
				return true
			}
			line = line[at+2+closed+2:]
		default:
			line = line[at+1:]
		}
	}
}

// splitTail splits the text before a closing brace into what belongs to the last member's line
// (head) and the white space that places the brace (tail): from the last line break on, or,
// on one line, the spaces before the brace.
func splitTail(extra []byte) (head, tail []byte) {
	if at := lastBreak(extra); at >= 0 && isSpace(extra[at:]) {
		return extra[:at], extra[at:]
	}
	head = bytes.TrimRight(extra, " \t")
	return head, extra[len(head):]
}

// lastBreak is where the last line break of b starts ("\r\n" or "\n"), or -1.
func lastBreak(b []byte) int {
	at := bytes.LastIndexByte(b, '\n')
	if at > 0 && b[at-1] == '\r' {
		at--
	}
	return at
}

// spaceAt is the white space b starts with.
func spaceAt(b []byte) []byte {
	return b[:len(b)-len(bytes.TrimLeft(b, " \t\r\n"))]
}

// isSpace reports whether b holds white space only: no comment.
func isSpace(b []byte) bool {
	return len(bytes.TrimLeft(b, " \t\r\n")) == 0
}

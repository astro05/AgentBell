// SPDX-License-Identifier: MIT

package edit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/tailscale/hujson"
)

// JSONDoc is a JSON or JSONC file that is changed as text: an entry is added in the file's own
// indentation and line endings, and taken out with exactly the bytes that were added. Nothing
// else is rewritten (SPEC-Setup-001 D2).
//
// The syntax tree is only read, to find where things are; after each change the text is read
// again.
type JSONDoc struct {
	format  Format
	bom     bool   // the file starts with a UTF-8 byte order mark
	text    []byte // the file without that mark
	deleted bool   // nothing of the file is left, and it wasn't there before AgentBell
}

// The UTF-8 byte order mark some Windows editors put at the start of a file.
var byteOrderMark = []byte{0xEF, 0xBB, 0xBF}

// The indentation of a file that shows none of its own.
const defaultIndent = "  "

// OpenJSON reads a JSON (strict) or JSONC file. A file that doesn't exist (nil) or holds white
// space only is a document without content. A file that can't be read as its format is refused
// with E_PARSE, naming the line and column.
func OpenJSON(b []byte, f Format) (*JSONDoc, error) {
	d := &JSONDoc{format: f, bom: bytes.HasPrefix(b, byteOrderMark)}
	d.text = bytes.Clone(bytes.TrimPrefix(b, byteOrderMark))
	if _, err := d.parse(); err != nil {
		return nil, err
	}
	return d, nil
}

// Bytes is the file as it shall be written; nil when it shall be deleted.
func (d *JSONDoc) Bytes() []byte {
	if d.deleted {
		return nil
	}
	if d.bom {
		return append(bytes.Clone(byteOrderMark), d.text...)
	}
	return bytes.Clone(d.text)
}

// parse reads the text; the root is nil for a document without content.
func (d *JSONDoc) parse() (root *hujson.Value, err error) {
	return parseJSON(d.text, d.format)
}

func parseJSON(text []byte, f Format) (*hujson.Value, error) {
	if len(bytes.TrimSpace(text)) == 0 {
		return nil, nil //nolint:nilnil // no content is not an error: the caller starts the file
	}
	if f == FormatJSON {
		var whole any
		if err := json.Unmarshal(text, &whole); err != nil {
			var syntax *json.SyntaxError
			if errors.As(err, &syntax) {
				return nil, parseError(position(text, int(syntax.Offset)))
			}
			return nil, parseError(1, 1)
		}
	}
	value, err := hujson.Parse(text)
	if err != nil {
		// hujson's errors start with the position; the rest may quote the file, so it is dropped.
		line, column := 1, 1
		if _, scanErr := fmt.Sscanf(err.Error(), "hujson: line %d, column %d:", &line, &column); scanErr != nil {
			line, column = 1, 1
		}
		return nil, parseError(line, column)
	}
	if _, ok := value.Value.(*hujson.Object); !ok {
		// Where the value starts, after white space and comments.
		line, column := position(text, len(value.BeforeExtra)+1)
		return nil, &Error{Code: CodeParse, Message: fmt.Sprintf("line %d, column %d: its top level is not an object { … }", line, column)}
	}
	return &value, nil
}

func parseError(line, column int) *Error {
	return &Error{Code: CodeParse, Message: fmt.Sprintf("line %d, column %d", line, column)}
}

// position is the line and column, both from 1, of the byte before offset: where encoding/json
// stopped reading.
func position(text []byte, offset int) (line, column int) {
	offset = min(max(offset-1, 0), len(text))
	line = 1 + bytes.Count(text[:offset], []byte("\n"))
	column = offset - (bytes.LastIndexByte(text[:offset], '\n') + 1) + 1
	return line, column
}

// Append adds value, compact JSON, at the end of the array that pointer names ("/hooks/Stop"),
// and first makes the objects and the array on the way that the file doesn't have. What it adds
// is written the way the file is: its indentation, its line endings, and on one line where the
// array is on one line.
func (d *JSONDoc) Append(pointer string, value []byte) error {
	before, deleted := bytes.Clone(d.text), d.deleted
	had := len(d.Elements(pointer))
	if err := d.add(pointer, value); err != nil {
		return err
	}
	// The entry must be there now as the last of its list, read as the file's reader reads it:
	// text that landed anywhere else (inside a comment, say) is never written.
	if now := d.Elements(pointer); len(now) != had+1 || !bytes.Equal(now[had], standard(value)) {
		d.text, d.deleted = before, deleted
		keys, _ := splitPointer(pointer)
		return &Error{Code: CodeConflict, Message: fmt.Sprintf("%q can't take another entry the way it is written", strings.Join(keys, "."))}
	}
	return nil
}

func (d *JSONDoc) add(pointer string, value []byte) error {
	keys, err := splitPointer(pointer)
	if err != nil {
		return err
	}
	root, err := d.parse()
	if err != nil {
		return err
	}
	if root == nil {
		// A new file: AgentBell's entries alone, in the default style.
		d.text = append(pretty(nest(keys, value), "", defaultIndent, "\n"), '\n')
		d.deleted = false
		return nil
	}
	at := root
	for i, key := range keys {
		obj, ok := at.Value.(*hujson.Object)
		if !ok {
			return conflict(keys[:i], "an object { … }")
		}
		next := memberValue(obj, key)
		if next == nil {
			added := nest(keys[i+1:], value)
			return d.insert(d.itemsOf(at), func(indent string, lines bool) []byte {
				name, _ := json.Marshal(key)
				if lines {
					return append(append(name, ": "...), pretty(added, indent, d.indentUnit(root), d.lineEnd())...)
				}
				return append(append(name, d.afterColon(obj)...), added...)
			})
		}
		at = next
	}
	if _, ok := at.Value.(*hujson.Array); !ok {
		return conflict(keys, "a list [ … ]")
	}
	return d.insert(d.itemsOf(at), func(indent string, lines bool) []byte {
		if lines {
			return pretty(value, indent, d.indentUnit(root), d.lineEnd())
		}
		return bytes.Clone(value)
	})
}

// RemoveWhere takes out of the array that pointer names every element match says yes to, and
// returns how many. match gets the element as compact, standard JSON.
//
// An array that is left empty goes too, with the objects around it that are left empty, unless
// backup, the file as it was before AgentBell first changed it, shows that it was there
// (SPEC-Setup-001 D4). backup is nil when there was no file: then a document left without content
// is one to delete.
func (d *JSONDoc) RemoveWhere(pointer string, match func(elem []byte) bool, backup []byte) (n int, err error) {
	keys, err := splitPointer(pointer)
	if err != nil {
		return 0, err
	}
	for {
		root, err := d.parse()
		if err != nil {
			return n, err
		}
		at := lookup(root, keys)
		if at == nil {
			return n, nil
		}
		arr, ok := at.Value.(*hujson.Array)
		if !ok {
			return n, nil
		}
		found := -1
		for i := range arr.Elements {
			if match(standard(d.text[arr.Elements[i].StartOffset:arr.Elements[i].EndOffset])) {
				found = i
				break
			}
		}
		if found < 0 {
			return n, nil
		}
		n++
		if len(arr.Elements) > 1 {
			d.remove(d.itemsOf(at), found)
			continue
		}
		d.removeLast(root, keys, backup)
		return n, nil
	}
}

// Elements returns the elements of the array that pointer names, each as compact, standard JSON,
// the way RemoveWhere's match gets them. It is nil when there is no such array.
func (d *JSONDoc) Elements(pointer string) [][]byte {
	keys, err := splitPointer(pointer)
	if err != nil {
		return nil
	}
	root, err := d.parse()
	if err != nil {
		return nil
	}
	at := lookup(root, keys)
	if at == nil {
		return nil
	}
	arr, ok := at.Value.(*hujson.Array)
	if !ok {
		return nil
	}
	elems := make([][]byte, 0, len(arr.Elements))
	for i := range arr.Elements {
		elems = append(elems, standard(d.text[arr.Elements[i].StartOffset:arr.Elements[i].EndOffset]))
	}
	return elems
}

// standard is a value's text as compact JSON without comments.
func standard(text []byte) []byte {
	value, err := hujson.Parse(text)
	if err != nil {
		return text
	}
	value.Standardize()
	var compact bytes.Buffer
	if err := json.Compact(&compact, value.Pack()); err != nil {
		return text
	}
	return compact.Bytes()
}

// items is a container (object or array) as text positions: its brackets and what it holds.
type items struct {
	open, close int // where its opening and closing bracket are
	list        []item
	object      bool
}

// item is one member of an object or one element of an array.
type item struct {
	start, end int  // the item's text, from a member's name on
	comma      int  // where the comma after it is; -1 when none follows
	beforeEnd  int  // where the text between the item and its comma ends (= comma, or end)
	spaced     bool // a member has white space after its colon
}

func (d *JSONDoc) itemsOf(v *hujson.Value) items {
	c := items{open: v.StartOffset, close: v.EndOffset - 1}
	add := func(start int, value *hujson.Value, last, spaced bool) {
		it := item{start: start, end: value.EndOffset, comma: -1, beforeEnd: value.EndOffset, spaced: spaced}
		if !last || value.AfterExtra != nil {
			it.comma = value.EndOffset + len(value.AfterExtra)
			it.beforeEnd = it.comma
		}
		c.list = append(c.list, it)
	}
	switch container := v.Value.(type) {
	case *hujson.Object:
		c.object = true
		for i := range container.Members {
			m := &container.Members[i]
			add(m.Name.StartOffset, &m.Value, i == len(container.Members)-1, len(m.Value.BeforeExtra) > 0)
		}
	case *hujson.Array:
		for i := range container.Elements {
			add(container.Elements[i].StartOffset, &container.Elements[i], i == len(container.Elements)-1, false)
		}
	}
	return c
}

// insert adds an item at the end of c. render writes the item: over several lines, each after
// the first starting with indent, or on one line.
//
// What is added is the item, the white space before it, and one comma: after the item that was
// last, or, in a container that ends its items with a comma, after the new one. The white space
// is put where the text before it is no white space, so that remove finds exactly it again.
func (d *JSONDoc) insert(c items, render func(indent string, lines bool) []byte) error {
	before := bytes.Clone(d.text)
	n := len(c.list)
	if n == 0 {
		d.insertFirst(c, render)
	} else {
		last := c.list[n-1]
		gap := d.text[d.spaceBefore(last.start, c.open+1):last.start]
		if n == 1 && len(gap) == 0 && (!c.object || last.spaced) {
			gap = []byte(" ") // [1] becomes [1, 2]
		}
		// Where the new item goes: after everything that follows the last one, a comment too.
		after := last.end
		if last.comma >= 0 {
			after = last.comma + 1
		}
		at := d.spaceBefore(c.close, after)
		if len(bytes.TrimSpace(d.text[after:at])) > 0 && bytes.IndexByte(gap, '\n') < 0 {
			// A comment follows the last item on its line, and it may run to the end of that
			// line: the new item starts a line of its own.
			gap = []byte(d.lineEnd() + d.lineIndent(last.start))
		}
		lines := bytes.IndexByte(gap, '\n') >= 0
		added := append(bytes.Clone(gap), render(indentOf(gap), lines)...)
		if last.comma >= 0 {
			// The container ends its items with a comma: so does the new one.
			d.splice(at, 0, append(added, ','))
		} else {
			d.splice(at, 0, added)
			d.splice(last.end, 0, []byte(","))
		}
	}
	if _, err := d.parse(); err != nil {
		d.text = before
		return fmt.Errorf("edit: adding an entry broke the file: %w", err)
	}
	return nil
}

// insertFirst adds the first item of an empty container.
func (d *JSONDoc) insertFirst(c items, render func(indent string, lines bool) []byte) {
	// On one line only in a file that is all on one line.
	lines := bytes.IndexByte(bytes.TrimSpace(d.text), '\n') >= 0 || len(bytes.TrimSpace(d.text)) == c.close-c.open+1
	if !lines {
		d.splice(d.spaceBefore(c.close, c.open+1), 0, render("", false))
		return
	}
	own := d.lineIndent(c.open)
	child := own + d.unit()
	lead := d.lineEnd() + child
	inner := d.text[c.open+1 : c.close]
	if len(bytes.TrimSpace(inner)) == 0 {
		// Nothing but white space between the brackets: the closing one gets a line of its own.
		d.splice(c.open+1, len(inner), []byte(lead+string(render(child, true))+d.lineEnd()+own))
		return
	}
	// A comment between the brackets stays where it is, before the new item.
	d.splice(d.spaceBefore(c.close, c.open+1), 0, []byte(lead+string(render(child, true))))
}

// remove takes item i out of c, which holds other items too: the item, the white space before
// it, and one comma (the one after it, or for the last item of a container that doesn't end
// its items with a comma, the one before it).
func (d *JSONDoc) remove(c items, i int) {
	it := c.list[i]
	floor := c.open + 1
	if i > 0 {
		floor = c.list[i-1].end
		if c.list[i-1].comma >= 0 {
			floor = c.list[i-1].comma + 1
		}
	}
	start := d.spaceBefore(it.start, floor)
	if it.comma >= 0 {
		d.splice(it.comma, 1, nil)
		d.splice(start, it.end-start, nil)
		return
	}
	d.splice(start, it.end-start, nil)
	d.splice(c.list[i-1].comma, 1, nil)
}

// removeLast takes the only element out of the array at keys, and with it every container
// that it leaves empty and that backup doesn't show.
func (d *JSONDoc) removeLast(root *hujson.Value, keys []string, backup []byte) {
	was, readable := (*hujson.Value)(nil), false
	if backup != nil {
		v, err := parseJSON(bytes.TrimPrefix(backup, byteOrderMark), FormatJSONC)
		was, readable = v, err == nil
	}
	// A backup that can't be read says nothing: then every container stays.
	inBackup := func(keys []string) *hujson.Value {
		if !readable {
			return nil
		}
		return lookup(was, keys)
	}

	// level is how many of keys name the container that stays; it loses the item below it.
	level := len(keys)
	for backup == nil || (readable && inBackup(keys[:level]) == nil) {
		if level == 0 {
			// The file held nothing before AgentBell, and holds nothing else now.
			if backup == nil {
				d.deleted, d.text = true, nil
			} else {
				d.text = bytes.Clone(bytes.TrimPrefix(backup, byteOrderMark))
			}
			return
		}
		level--
		if parent := lookup(root, keys[:level]); len(d.itemsOf(parent).list) > 1 {
			break
		}
	}
	stays := lookup(root, keys[:level])
	c := d.itemsOf(stays)
	at := 0
	if level < len(keys) {
		at = memberIndex(stays.Value.(*hujson.Object), keys[level])
	}
	if len(c.list) > 1 {
		d.remove(c, at)
		return
	}
	// The container stays, empty. Where the backup shows it empty, it gets that text back.
	if old := inBackup(keys[:level]); old != nil && len(d.itemsOf(old).list) == 0 {
		d.splice(c.open, c.close+1-c.open, bytes.TrimPrefix(backup, byteOrderMark)[old.StartOffset:old.EndOffset])
		return
	}
	start := d.spaceBefore(c.list[0].start, c.open+1)
	d.splice(start, c.list[0].end-start, nil)
}

// splice replaces n bytes at offset with text.
func (d *JSONDoc) splice(offset, n int, text []byte) {
	out := make([]byte, 0, len(d.text)-n+len(text))
	out = append(out, d.text[:offset]...)
	out = append(out, text...)
	d.text = append(out, d.text[offset+n:]...)
}

// spaceBefore is where the white space that ends at offset starts, floor at the lowest.
func (d *JSONDoc) spaceBefore(offset, floor int) int {
	for offset > floor && strings.IndexByte(" \t\r\n", d.text[offset-1]) >= 0 {
		offset--
	}
	return offset
}

// lineIndent is the white space that starts the line offset is on.
func (d *JSONDoc) lineIndent(offset int) string {
	start := bytes.LastIndexByte(d.text[:offset], '\n') + 1
	end := start
	for end < len(d.text) && (d.text[end] == ' ' || d.text[end] == '\t') {
		end++
	}
	return string(d.text[start:end])
}

// unit is one level of the file's indentation; see indentUnit.
func (d *JSONDoc) unit() string {
	root, err := d.parse()
	if err != nil || root == nil {
		return defaultIndent
	}
	return d.indentUnit(root)
}

// indentUnit is one level of the file's own indentation, read from the first member of its top
// level.
func (d *JSONDoc) indentUnit(root *hujson.Value) string {
	if obj, ok := root.Value.(*hujson.Object); ok && len(obj.Members) > 0 {
		if unit := indentOf(d.text[root.StartOffset+1 : obj.Members[0].Name.StartOffset]); unit != "" {
			return unit
		}
	}
	return defaultIndent
}

// lineEnd is how the file ends its lines.
func (d *JSONDoc) lineEnd() string {
	if bytes.Contains(d.text, []byte("\r\n")) {
		return "\r\n"
	}
	return "\n"
}

// afterColon is what obj, written on one line, puts between a name's colon and its value.
func (d *JSONDoc) afterColon(obj *hujson.Object) string {
	if n := len(obj.Members); n > 0 && len(obj.Members[n-1].Value.BeforeExtra) == 0 {
		return ":"
	}
	return ": "
}

// indentOf is what follows the last line break of gap: the indentation of the line it leads to.
// It is "" for a gap without a line break.
func indentOf(gap []byte) string {
	at := bytes.LastIndexByte(gap, '\n')
	if at < 0 {
		return ""
	}
	return string(bytes.TrimLeft(gap[at+1:], "\r"))
}

// pretty writes compact JSON over several lines: every line after the first starts with indent,
// and each level adds unit.
func pretty(compact []byte, indent, unit, lineEnd string) []byte {
	var out bytes.Buffer
	if err := json.Indent(&out, compact, indent, unit); err != nil {
		return bytes.Clone(compact) // not JSON: the check after the change refuses it
	}
	return bytes.ReplaceAll(out.Bytes(), []byte("\n"), []byte(lineEnd))
}

// nest wraps value in the array, and the objects around it, that keys name:
// nest(["hooks","Stop"], v) is {"hooks":{"Stop":[v]}}, and nest(nil, v) is [v].
func nest(keys []string, value []byte) []byte {
	out := append(append([]byte("["), value...), ']')
	for i := len(keys) - 1; i >= 0; i-- {
		name, _ := json.Marshal(keys[i])
		out = append(append(append(append([]byte("{"), name...), ':'), out...), '}')
	}
	return out
}

// lookup follows keys from root through objects; nil when the way ends early.
func lookup(root *hujson.Value, keys []string) *hujson.Value {
	at := root
	for _, key := range keys {
		if at == nil {
			return nil
		}
		obj, ok := at.Value.(*hujson.Object)
		if !ok {
			return nil
		}
		at = memberValue(obj, key)
	}
	return at
}

// memberIndex is where obj holds the member called key, or -1. Of several it is the last: the
// one whose value counts.
func memberIndex(obj *hujson.Object, key string) int {
	for i := len(obj.Members) - 1; i >= 0; i-- {
		if lit, ok := obj.Members[i].Name.Value.(hujson.Literal); ok && lit.String() == key {
			return i
		}
	}
	return -1
}

func memberValue(obj *hujson.Object, key string) *hujson.Value {
	if i := memberIndex(obj, key); i >= 0 {
		return &obj.Members[i].Value
	}
	return nil
}

// splitPointer reads a JSON pointer (RFC 6901) to a member of nested objects.
func splitPointer(pointer string) ([]string, error) {
	if !strings.HasPrefix(pointer, "/") {
		return nil, fmt.Errorf("edit: %q is no JSON pointer to a member", pointer)
	}
	keys := strings.Split(pointer[1:], "/")
	for i, key := range keys {
		keys[i] = strings.ReplaceAll(strings.ReplaceAll(key, "~1", "/"), "~0", "~")
	}
	return keys, nil
}

// conflict is the error for a setting that is there, but not as what AgentBell needs.
func conflict(keys []string, want string) *Error {
	return &Error{Code: CodeConflict, Message: fmt.Sprintf("%q is not %s", strings.Join(keys, "."), want)}
}

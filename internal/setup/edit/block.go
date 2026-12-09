// SPDX-License-Identifier: MIT

package edit

import (
	"bytes"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/pelletier/go-toml/v2"
)

// The comment lines that delimit the AgentBell block of a TOML, YAML or script file
// (SPEC-Setup-001 D3). They are comments in all three, so they add no field to any format.
const (
	blockStart = "# >>> agentbell >>>"
	blockEnd   = "# <<< agentbell <<<"
)

// BlockPos is where a new AgentBell block goes.
type BlockPos int

// The places of a block.
const (
	BlockAtEnd          BlockPos = iota // after everything else
	BlockAfterFirstLine                 // after a script's shebang line; before everything without one
)

// SetBlock puts body, the lines between the two marker lines, into b as its AgentBell block. A
// block that is there is replaced where it is. A new one is added at pos, after a line break of
// its own (none in an empty file), and ends with a line break; it is written with the line
// endings of b.
//
// check, when not nil, reads the result as the file's format. If it fails, the block would break
// the file: SetBlock returns E_CONFLICT and nothing changes.
func SetBlock(b []byte, body string, pos BlockPos, check func([]byte) error) ([]byte, error) {
	lineEnd := "\n"
	if bytes.Contains(b, []byte("\r\n")) {
		lineEnd = "\r\n"
	}
	body = strings.ReplaceAll(body, "\r\n", "\n") // written with the file's line endings, whatever the body has
	lines := append([]string{blockStart}, strings.Split(strings.TrimSuffix(body, "\n"), "\n")...)
	block := strings.Join(append(lines, blockEnd), lineEnd) + lineEnd

	var out []byte
	switch start, end, found := findBlock(b); {
	case found && end < 0:
		return nil, &Error{Code: CodeConflict, Message: "its AgentBell block has no end line (" + blockEnd + ")"}
	case found:
		out = append(append(bytes.Clone(b[:start]), block...), b[end:]...)
	default:
		at, lead := len(b), len(b) > 0
		if pos == BlockAfterFirstLine {
			first := bytes.IndexByte(b, '\n')
			switch {
			case first >= 0 && bytes.HasPrefix(b, []byte("#!")):
				at = first + 1
			case !bytes.HasPrefix(b, []byte("#!")):
				// A script without a shebang has no line that must stay first: the block goes
				// before everything, so it runs even when the script exits early.
				at, lead = 0, false
			}
		}
		if lead {
			block = lineEnd + block
		}
		out = append(append(bytes.Clone(b[:at]), block...), b[at:]...)
	}
	if check != nil {
		if err := check(out); err != nil {
			return nil, &Error{Code: CodeConflict, Message: "the file can't be read any more with AgentBell's lines added to it"}
		}
	}
	return out, nil
}

// RemoveBlock takes the AgentBell block out of b, with the line break SetBlock put before it:
// the exact inverse of SetBlock on a file that had no block. A file without a whole block comes
// back as it is.
func RemoveBlock(b []byte) []byte {
	start, end, found := findBlock(b)
	if !found || end < 0 {
		return b
	}
	// The line break before the block is the kind the block's own lines end with.
	lead := "\n"
	if bytes.HasPrefix(b[start+len(blockStart):], []byte("\r\n")) {
		lead = "\r\n"
	}
	// Unless what comes after the block would then join the line before it: lines another
	// program added after a block that ends a file without a final line break.
	if pre, ok := bytes.CutSuffix(b[:start], []byte(lead)); ok && (end == len(b) || len(pre) == 0 || bytes.HasSuffix(pre, []byte("\n"))) {
		start -= len(lead)
	}
	return append(bytes.Clone(b[:start]), b[end:]...)
}

// AfterBlock puts text, whole lines, right after the end line of the AgentBell block of b, with
// the line endings of b: lines another program wrote into the block that must outlive it. A file
// without a whole block comes back as it is.
func AfterBlock(b []byte, text string) []byte {
	_, end, found := findBlock(b)
	if !found || end < 0 || text == "" {
		return b
	}
	lineEnd := "\n"
	if bytes.Contains(b, []byte("\r\n")) {
		lineEnd = "\r\n"
	}
	text = strings.ReplaceAll(strings.TrimSuffix(strings.ReplaceAll(text, "\r\n", "\n"), "\n"), "\n", lineEnd) + lineEnd
	if end == len(b) && !bytes.HasSuffix(b, []byte("\n")) {
		text = lineEnd + text // the end line is the file's last, without a line break
	}
	return append(append(bytes.Clone(b[:end]), text...), b[end:]...)
}

// HasBlock reports whether b holds an AgentBell block, and returns the lines between its marker
// lines, each ending in "\n".
func HasBlock(b []byte) (body string, ok bool) {
	start, end, found := findBlock(b)
	if !found || end < 0 {
		return "", false
	}
	inner := string(b[start:end])
	inner = inner[strings.IndexByte(inner, '\n')+1:] // after the start line
	inner = inner[:strings.LastIndex(inner, blockEnd)]
	return strings.ReplaceAll(inner, "\r\n", "\n"), true
}

// findBlock is where the AgentBell block of b starts and where the text after it starts: from
// its start line through its end line and that line's break. found without an end (-1) is a
// start line that no end line follows.
func findBlock(b []byte) (start, end int, found bool) {
	start = lineAt(b, 0, blockStart)
	if start < 0 {
		return 0, 0, false
	}
	last := lineAt(b, start+len(blockStart), blockEnd)
	if last < 0 {
		return start, -1, true
	}
	end = last + len(blockEnd)
	if rest := b[end:]; bytes.HasPrefix(rest, []byte("\r\n")) {
		end += 2
	} else if bytes.HasPrefix(rest, []byte("\n")) {
		end++
	}
	return start, end, true
}

// lineAt is where, from offset from on, a line that is exactly text starts; -1 when none does.
func lineAt(b []byte, from int, text string) int {
	for from <= len(b) {
		at := bytes.Index(b[from:], []byte(text))
		if at < 0 {
			return -1
		}
		at += from
		after := b[at+len(text):]
		startsLine := at == 0 || b[at-1] == '\n'
		endsLine := len(after) == 0 || after[0] == '\n' || bytes.HasPrefix(after, []byte("\r\n"))
		if startsLine && endsLine {
			return at
		}
		from = at + len(text)
	}
	return -1
}

// CheckTOML reports why b can't be read as TOML.
func CheckTOML(b []byte) error {
	var whole map[string]any
	return toml.Unmarshal(b, &whole)
}

// CheckYAML reports why b can't be read as YAML. A key that is written twice in one mapping is
// such a reason.
func CheckYAML(b []byte) error {
	var whole any
	return yaml.Unmarshal(b, &whole)
}

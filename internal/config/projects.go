// SPDX-License-Identifier: MIT

package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/tailscale/hujson"
)

// ProjectSettings is one Project Sound (SPEC-001 0.15.0, D17).
type ProjectSettings struct {
	Folder string // absolute and cleaned
	Sound  SoundRef
}

// The key of the Project Sounds in the file, the names of an entry's members, and the dotted key
// `config` takes with --project.
const (
	keyProjects     = "projects"
	keyFolder       = "folder"
	keyProjectSound = "project.sound"

	// ProjectSoundKey is the dotted key of a Project Sound: the one key that takes --project.
	ProjectSoundKey = keyProjectSound
)

// ProjectSound is the Project Sound for folder: the entry whose Folder is the folder or holds it,
// matched by whole path elements (case-insensitive on Windows and macOS), the longest Folder
// winning.
func (c Config) ProjectSound(folder string) (SoundRef, bool) {
	return c.projectSound(runtime.GOOS, folder)
}

func (c Config) projectSound(goos, folder string) (SoundRef, bool) {
	if folder == "" {
		return "", false
	}
	folder = filepath.Clean(folder)
	best, found := -1, SoundRef("")
	for _, p := range c.Projects {
		if within(goos, p.Folder, folder) && len(p.Folder) > best {
			best, found = len(p.Folder), p.Sound
		}
	}
	return found, best >= 0
}

// within reports whether folder is parent or below it, by whole path elements.
func within(goos, parent, folder string) bool {
	if sameFolder(goos, parent, folder) {
		return true
	}
	if len(folder) <= len(parent) {
		return false
	}
	prefix := parent
	if !strings.HasSuffix(prefix, string(filepath.Separator)) && !strings.HasSuffix(prefix, "/") {
		if c := folder[len(parent)]; c != filepath.Separator && c != '/' {
			return false
		}
	}
	return sameFolder(goos, prefix, folder[:len(prefix)])
}

// sameFolder compares two cleaned folders as the OS does: Windows and macOS ignore case.
func sameFolder(goos, a, b string) bool {
	if goos == "windows" || goos == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// projects reads the "projects" array of the file.
func (l *loader) projects(v hujson.Value) {
	arr, ok := v.Value.(*hujson.Array)
	if !ok {
		l.problem(keyProjects, CodeValue, "must be a list [ … ] of {folder, sound}; ignored")
		return
	}
	for i, e := range arr.Elements {
		key := fmt.Sprintf("%s[%d]", keyProjects, i)
		obj, ok := e.Value.(*hujson.Object)
		if !ok {
			l.problem(key, CodeValue, "must be an object {folder, sound}; ignored")
			continue
		}
		var p ProjectSettings
		bad := false
		for _, m := range obj.Members {
			lit, _ := m.Value.Value.(hujson.Literal)
			switch name(m) {
			case keyFolder:
				if lit.Kind() != '"' || !filepath.IsAbs(lit.String()) {
					bad = true
					continue
				}
				p.Folder = filepath.Clean(lit.String())
			case "sound":
				ref := SoundRef(lit.String())
				if lit.Kind() != '"' || !ref.valid() {
					bad = true
					continue
				}
				p.Sound = ref
			}
		}
		if bad || p.Folder == "" || p.Sound == "" {
			l.problem(key, CodeValue, `must have an absolute "folder" and a "sound": `+soundChoices()+` or the full path of a .wav file; ignored`)
			continue
		}
		// Of two entries for one folder, the last counts.
		l.config.Projects = slices.DeleteFunc(l.config.Projects, func(q ProjectSettings) bool {
			return sameFolder(runtime.GOOS, q.Folder, p.Folder)
		})
		l.config.Projects = append(l.config.Projects, p)
	}
}

// SetProject gives the folder the Project Sound value, replacing the entry of the same folder
// or adding one. The folder must exist. Errors as Set's.
func SetProject(path, folder, value string) error {
	folder = filepath.Clean(folder)
	if info, err := os.Stat(folder); err != nil || !info.IsDir() {
		return &Error{Code: CodeValue, Message: fmt.Sprintf("%s: there is no folder %s", keyProjectSound, folder)}
	}
	lit, err := literal(keySoundDefault, value)
	if err != nil {
		var e *Error
		if errors.As(err, &e) {
			e.Message = strings.Replace(e.Message, keySoundDefault, keyProjectSound, 1)
		}
		return err
	}
	return change(path, true, func(doc *document) (bool, error) { return doc.setProject(folder, lit) })
}

// UnsetProject removes the Project Sound entry of folder; none is a no-op.
func UnsetProject(path, folder string) error {
	folder = filepath.Clean(folder)
	return change(path, false, func(doc *document) (bool, error) { return doc.removeProject(folder), nil })
}

// projectsArray is the file's "projects" array; nil when the file has none.
func (d *document) projectsArray() (*hujson.Array, error) {
	m := member(d.root, keyProjects)
	if m == nil {
		return nil, nil
	}
	arr, ok := m.Value.Value.(*hujson.Array)
	if !ok {
		return nil, &Error{Code: CodeParse, Message: fmt.Sprintf("%q in the config file is not a list [ … ]; fix or remove it", keyProjects)}
	}
	return arr, nil
}

// entryOf is the last entry of arr whose folder is folder, or -1.
func entryOf(arr *hujson.Array, folder string) int {
	for i := len(arr.Elements) - 1; i >= 0; i-- {
		obj, ok := arr.Elements[i].Value.(*hujson.Object)
		if !ok {
			continue
		}
		if m := member(obj, keyFolder); m != nil {
			lit, _ := m.Value.Value.(hujson.Literal)
			if lit.Kind() == '"' && filepath.IsAbs(lit.String()) && sameFolder(runtime.GOOS, filepath.Clean(lit.String()), folder) {
				return i
			}
		}
	}
	return -1
}

func (d *document) setProject(folder string, lit hujson.Literal) (bool, error) {
	arr, err := d.projectsArray()
	if err != nil {
		return false, err
	}
	indent := d.indent()
	if arr == nil {
		arr = &hujson.Array{AfterExtra: hujson.Extra("\n" + indent)}
		d.insert(d.root, keyProjects, arr)
	}
	if i := entryOf(arr, folder); i >= 0 {
		obj := arr.Elements[i].Value.(*hujson.Object)
		m := member(obj, "sound")
		if m == nil {
			d.insert(obj, "sound", lit)
			return true, nil
		}
		if old, ok := m.Value.Value.(hujson.Literal); ok && old.Kind() == lit.Kind() && old.String() == lit.String() {
			return false, nil
		}
		m.Value.Value = lit
		return true, nil
	}
	quoted, _ := json.Marshal(folder)
	entry, err := hujson.Parse([]byte(`{"` + keyFolder + `": ` + string(quoted) + `, "sound": ` + string(lit) + `}`))
	if err != nil {
		return false, err
	}
	entry.BeforeExtra = hujson.Extra("\n" + indent + indent)
	if n := len(arr.Elements); n > 0 {
		last := arr.Elements[n-1]
		if at := lastBreak(last.BeforeExtra); at >= 0 && isSpace(last.BeforeExtra[at:]) {
			entry.BeforeExtra = slices.Clone(last.BeforeExtra[at:])
		}
		if last.AfterExtra != nil { // the file ends its lists with a comma: so does the new last entry
			entry.AfterExtra = hujson.Extra{}
		}
	}
	arr.Elements = append(arr.Elements, entry)
	return true, nil
}

func (d *document) removeProject(folder string) bool {
	arr, err := d.projectsArray()
	if err != nil || arr == nil {
		return false
	}
	changed := false
	for i := entryOf(arr, folder); i >= 0; i = entryOf(arr, folder) {
		n := len(arr.Elements)
		trailingComma := arr.Elements[n-1].AfterExtra != nil
		arr.Elements = slices.Delete(arr.Elements, i, i+1)
		if n := len(arr.Elements); n > 0 && i == n {
			last := &arr.Elements[n-1]
			if !trailingComma && last.AfterExtra != nil {
				arr.AfterExtra = append(slices.Clone(last.AfterExtra), arr.AfterExtra...)
				last.AfterExtra = nil
			}
		}
		changed = true
	}
	return changed
}

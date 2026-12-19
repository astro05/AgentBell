// SPDX-License-Identifier: MIT

package host

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows/registry"
)

// iconSettings is where Windows 11 keeps a key per notification area icon, with the program's
// path, the icon's uID and IsPromoted: 1 shows it on the taskbar, 0 keeps it under the ^ arrow.
const iconSettings = `Control Panel\NotifyIconSettings`

// Windows 10 TrayNotify\IconStreams layout: 20-byte header followed by 1640-byte entries, each
// starting with a ROT13 UTF-16LE path (528 bytes) and a uint32 state (0 overflow, 1 hide, 2 show).
const (
	trayNotifyKey        = `Software\Classes\Local Settings\Software\Microsoft\Windows\CurrentVersion\TrayNotify`
	iconStreamsValue     = "IconStreams"
	iconStreamsHeader    = 20
	iconStreamsEntry     = 1640
	iconStreamsPathBytes = 528
	iconStreamsStateOff  = 528
)

// promote shows the Tray icon on the taskbar (D15): it sets IsPromoted to 1 in the key of the
// icon of exe with uID uid, only when that key has no IsPromoted yet, so a choice the user made
// in Settings stands. It reports whether it found the key; it finds none before Explorer writes
// it, and none on Windows 10, which has no such keys.
func promote(root registry.Key, path, exe string, uid uint32) bool {
	parent, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return false
	}
	names, _ := parent.ReadSubKeyNames(-1)
	_ = parent.Close()
	for _, name := range names {
		k, err := registry.OpenKey(root, path+`\`+name, registry.QUERY_VALUE|registry.SET_VALUE)
		if err != nil {
			continue
		}
		got, _, err1 := k.GetStringValue("ExecutablePath")
		id, _, err2 := k.GetIntegerValue("UID")
		if err1 != nil || err2 != nil || id != uint64(uid) || !samePath(got, exe) {
			_ = k.Close()
			continue
		}
		if _, _, err := k.GetIntegerValue("IsPromoted"); errors.Is(err, registry.ErrNotExist) {
			_ = k.SetDWordValue("IsPromoted", 1)
		}
		_ = k.Close()
		return true
	}
	return false
}

// samePath reports whether stored, as Explorer writes it, names exe: the full path, or a known
// folder's GUID in braces then the rest of the path ("{6D809377-…}\AgentBell\agentbell.exe").
func samePath(stored, exe string) bool {
	if strings.EqualFold(stored, exe) {
		return true
	}
	if strings.HasPrefix(stored, "{") {
		if i := strings.Index(stored, `}\`); i > 0 {
			return strings.HasSuffix(strings.ToLower(exe), strings.ToLower(stored[i+1:]))
		}
	}
	return false
}

// promoteIconStreams promotes exe in Windows 10's TrayNotify\IconStreams from state 0 (overflow)
// to 2 (always show on the taskbar). Explicit user choices (1 hidden, 2 shown) are left untouched.
// Malformed data is never modified.
func promoteIconStreams(root registry.Key, path, exe string) (changed, found bool) {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false, false
	}
	defer func() { _ = k.Close() }()
	data, _, err := k.GetBinaryValue(iconStreamsValue)
	if err != nil || len(data) < iconStreamsHeader || (len(data)-iconStreamsHeader)%iconStreamsEntry != 0 {
		return false, false
	}
	out := slices.Clone(data)
	count := (len(out) - iconStreamsHeader) / iconStreamsEntry
	for i := range count {
		off := iconStreamsHeader + i*iconStreamsEntry
		entryPath := rot13UTF16(out[off : off+iconStreamsPathBytes])
		if !samePath(entryPath, exe) {
			continue
		}
		found = true
		state := binary.LittleEndian.Uint32(out[off+iconStreamsStateOff:])
		if state == 0 {
			binary.LittleEndian.PutUint32(out[off+iconStreamsStateOff:], 2)
			changed = true
		}
	}
	if changed {
		if err := k.SetBinaryValue(iconStreamsValue, out); err != nil {
			return false, found
		}
	}
	return changed, found
}

// rot13UTF16 decodes a null-terminated ROT13-obfuscated UTF-16LE path from IconStreams.
func rot13UTF16(b []byte) string {
	var units []uint16
	for i := 0; i+1 < len(b); i += 2 {
		u := binary.LittleEndian.Uint16(b[i:])
		if u == 0 {
			break
		}
		switch {
		case u >= 'A' && u <= 'Z':
			u = 'A' + (u-'A'+13)%26
		case u >= 'a' && u <= 'z':
			u = 'a' + (u-'a'+13)%26
		}
		units = append(units, u)
	}
	return string(utf16.Decode(units))
}

// promoteSoon runs promote for each of this program's icons (by uID) for up to 10 s: Explorer
// writes an icon's key a moment after the icon is added. On Windows 10 (no NotifyIconSettings),
// it falls back to TrayNotify\IconStreams so the bell is shown after the next Explorer start.
func promoteSoon(uids ...uint32) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	// If Windows 11's NotifyIconSettings key doesn't exist, try Windows 10's IconStreams.
	if k, err := registry.OpenKey(registry.CURRENT_USER, iconSettings, registry.ENUMERATE_SUB_KEYS); errors.Is(err, registry.ErrNotExist) {
		for range 10 {
			if _, found := promoteIconStreams(registry.CURRENT_USER, trayNotifyKey, exe); found {
				return
			}
			time.Sleep(time.Second)
		}
		return
	} else if err == nil {
		_ = k.Close()
	}
	for range 10 {
		uids = slices.DeleteFunc(uids, func(uid uint32) bool {
			return promote(registry.CURRENT_USER, iconSettings, exe, uid)
		})
		if len(uids) == 0 {
			return
		}
		time.Sleep(time.Second)
	}
}

// SPDX-License-Identifier: MIT

package host

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/windows/registry"
)

// iconSettings is where Windows 11 keeps a key per notification area icon, with the program's
// path, the icon's uID and IsPromoted: 1 shows it on the taskbar, 0 keeps it under the ^ arrow.
const iconSettings = `Control Panel\NotifyIconSettings`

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

// promoteSoon runs promote for each of this program's icons (by uID) for up to 10 s: Explorer
// writes an icon's key a moment after the icon is added.
func promoteSoon(uids ...uint32) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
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

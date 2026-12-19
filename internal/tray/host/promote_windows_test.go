// SPDX-License-Identifier: MIT

package host

import (
	"encoding/binary"
	"fmt"
	"os"
	"testing"
	"unicode/utf16"

	"golang.org/x/sys/windows/registry"
)

func TestPromote(t *testing.T) {
	t.Run("SPEC-Tray-001-AC-24 the icon is shown on the taskbar once, unless the user chose", func(t *testing.T) {
		base := fmt.Sprintf(`Software\AgentBellTest-%d`, os.Getpid())
		t.Cleanup(func() { deleteTree(registry.CURRENT_USER, base) })
		exe := `C:\Users\a\AppData\Local\Programs\agentbell\agentbell.exe`
		add := func(name, path string, uid uint32, promoted int) {
			k, _, err := registry.CreateKey(registry.CURRENT_USER, base+`\`+name, registry.ALL_ACCESS)
			if err != nil {
				t.Fatal(err)
			}
			defer k.Close()
			_ = k.SetStringValue("ExecutablePath", path)
			_ = k.SetDWordValue("UID", uid)
			if promoted >= 0 {
				_ = k.SetDWordValue("IsPromoted", uint32(promoted))
			}
		}
		promoted := func(name string) (uint64, bool) {
			k, err := registry.OpenKey(registry.CURRENT_USER, base+`\`+name, registry.QUERY_VALUE)
			if err != nil {
				t.Fatal(err)
			}
			defer k.Close()
			v, _, err := k.GetIntegerValue("IsPromoted")
			return v, err == nil
		}

		if promote(registry.CURRENT_USER, base, exe, 1) {
			t.Error("found a key before Explorer wrote one")
		}
		add("1", `C:\Tools\notes.exe`, 1, -1)
		add("2", `C:\USERS\A\AppData\Local\Programs\agentbell\AGENTBELL.exe`, 2, -1)
		add("3", `C:\USERS\A\AppData\Local\Programs\agentbell\AGENTBELL.exe`, 1, -1)
		if !promote(registry.CURRENT_USER, base, exe, 1) {
			t.Fatal("didn't find the icon's key")
		}
		if v, ok := promoted("3"); !ok || v != 1 {
			t.Errorf("IsPromoted %d %v; want 1", v, ok)
		}
		for _, other := range []string{"1", "2"} {
			if _, ok := promoted(other); ok {
				t.Errorf("key %s, another icon's, was changed", other)
			}
		}

		// The user hid it in Settings: it stays hidden.
		deleteTree(registry.CURRENT_USER, base)
		add("4", `{6D809377-6AF0-444B-8957-A3773F02200E}\agentbell\agentbell.exe`, 1, 0)
		if !promote(registry.CURRENT_USER, base, `C:\Program Files\agentbell\agentbell.exe`, 1) {
			t.Fatal("didn't find the known-folder key")
		}
		if v, _ := promoted("4"); v != 0 {
			t.Errorf("IsPromoted %d; want the user's 0 kept", v)
		}
	})

	t.Run("SPEC-Tray-001-AC-46 Windows 10 IconStreams promotes state 0 to 2 only", func(t *testing.T) {
		base := fmt.Sprintf(`Software\AgentBellIconStreamsTest-%d`, os.Getpid())
		t.Cleanup(func() { deleteTree(registry.CURRENT_USER, base) })
		exe := `C:\Users\a\AppData\Local\Programs\agentbell\agentbell.exe`
		makeBlob := func(entries ...struct {
			path  string
			state uint32
		}) []byte {
			buf := make([]byte, iconStreamsHeader+len(entries)*iconStreamsEntry)
			for i, e := range entries {
				off := iconStreamsHeader + i*iconStreamsEntry
				enc := utf16.Encode([]rune(rot13String(e.path)))
				for j, u := range enc {
					if j*2+1 >= iconStreamsPathBytes {
						break
					}
					binary.LittleEndian.PutUint16(buf[off+j*2:], u)
				}
				binary.LittleEndian.PutUint32(buf[off+iconStreamsStateOff:], e.state)
			}
			return buf
		}
		writeBlob := func(b []byte) {
			k, _, err := registry.CreateKey(registry.CURRENT_USER, base, registry.ALL_ACCESS)
			if err != nil {
				t.Fatal(err)
			}
			defer k.Close()
			if err := k.SetBinaryValue(iconStreamsValue, b); err != nil {
				t.Fatal(err)
			}
		}
		readState := func(idx int) uint32 {
			k, err := registry.OpenKey(registry.CURRENT_USER, base, registry.QUERY_VALUE)
			if err != nil {
				t.Fatal(err)
			}
			defer k.Close()
			b, _, err := k.GetBinaryValue(iconStreamsValue)
			if err != nil {
				t.Fatal(err)
			}
			return binary.LittleEndian.Uint32(b[iconStreamsHeader+idx*iconStreamsEntry+iconStreamsStateOff:])
		}
		type ent = struct {
			path  string
			state uint32
		}

		// Case 1: promote state 0 to 2, leave other app alone.
		writeBlob(makeBlob(ent{`C:\Tools\other.exe`, 0}, ent{`C:\USERS\A\AppData\Local\Programs\agentbell\AGENTBELL.exe`, 0}))
		changed, found := promoteIconStreams(registry.CURRENT_USER, base, exe)
		if !found || !changed {
			t.Fatalf("got changed=%v found=%v; want true, true", changed, found)
		}
		if got := readState(0); got != 0 {
			t.Errorf("other app state=%d; want 0", got)
		}
		if got := readState(1); got != 2 {
			t.Errorf("agentbell state=%d; want 2", got)
		}

		// Case 2: already 2 -> found, no write.
		changed, found = promoteIconStreams(registry.CURRENT_USER, base, exe)
		if !found || changed {
			t.Errorf("already promoted: got changed=%v found=%v; want false, true", changed, found)
		}

		// Case 3: explicit user hide (1) is respected.
		writeBlob(makeBlob(ent{exe, 1}))
		changed, found = promoteIconStreams(registry.CURRENT_USER, base, exe)
		if !found || changed {
			t.Errorf("explicit hide: got changed=%v found=%v; want false, true", changed, found)
		}
		if got := readState(0); got != 1 {
			t.Errorf("explicit hide state=%d; want 1", got)
		}

		// Case 4: malformed blob is untouched.
		bad := []byte("not-an-iconstream")
		writeBlob(bad)
		changed, found = promoteIconStreams(registry.CURRENT_USER, base, exe)
		if found || changed {
			t.Errorf("malformed: got changed=%v found=%v; want false, false", changed, found)
		}
	})
}

func rot13String(s string) string {
	b := []byte(s)
	for i, c := range b {
		switch {
		case c >= 'A' && c <= 'Z':
			b[i] = 'A' + (c-'A'+13)%26
		case c >= 'a' && c <= 'z':
			b[i] = 'a' + (c-'a'+13)%26
		}
	}
	return string(b)
}

// deleteTree removes path and its subkeys.
func deleteTree(root registry.Key, path string) {
	if k, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS); err == nil {
		names, _ := k.ReadSubKeyNames(-1)
		_ = k.Close()
		for _, n := range names {
			deleteTree(root, path+`\`+n)
		}
	}
	_ = registry.DeleteKey(root, path)
}

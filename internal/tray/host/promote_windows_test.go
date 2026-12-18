// SPDX-License-Identifier: MIT

package host

import (
	"fmt"
	"os"
	"testing"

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

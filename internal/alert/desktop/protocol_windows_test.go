// SPDX-License-Identifier: MIT

package desktop_test

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"

	"github.com/astro05/AgentBell/internal/alert/desktop"
)

// A scheme key of the tests' own: the real agentbell: scheme may be in use on this machine.
const testSchemeKey = `Software\AgentBell-test\Classes\agentbell`

// schemeValue reads one value of the test scheme; ok is false when it isn't there.
func schemeValue(sub, name string) (value string, ok bool) {
	key, err := registry.OpenKey(registry.CURRENT_USER, testSchemeKey+sub, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer key.Close()
	value, _, err = key.GetStringValue(name)
	return value, err == nil
}

func TestClickableToast(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-61 a toast with a Session opens agentbell:go, whose scheme runs this program's go", func(t *testing.T) {
		t.Cleanup(desktop.SetActivatorKey("")) // no activator: the URL is the click's way (D26)
		exe := `C:\Program Files\AgentBell\agentbell.exe`
		t.Cleanup(desktop.SetScheme(testSchemeKey, func() (string, error) { return exe, nil }))
		t.Cleanup(func() {
			_ = desktop.RemoveAll(testAppID)
			_ = registry.DeleteKey(registry.CURRENT_USER, `Software\AgentBell-test\Classes`)
			_ = registry.DeleteKey(registry.CURRENT_USER, `Software\AgentBell-test`)
		})
		if err := desktop.RemoveAll(testAppID); err != nil {
			t.Fatal(err)
		}
		if got := desktop.SchemeState(); got != "not registered" {
			t.Errorf("before any toast the scheme is %q; want not registered", got)
		}

		var pushed []string
		toast := desktop.NewToast(testAppID, func(_, xml string) error { pushed = append(pushed, xml); return nil })
		const session = "0123456789abcdef"
		n := desktop.Notification{Key: "claude-code-3fa9c2e1", Title: "Claude Code · shop: needs your input", Body: "Allow?", Session: session}
		const clickable = `<toast launch="agentbell:go?session=0123456789abcdef" activationType="protocol">`

		if err := toast.Show(t.Context(), n); err != nil {
			t.Fatal(err)
		}
		if len(pushed) != 1 || !strings.HasPrefix(pushed[0], clickable+"<visual>") {
			t.Fatalf("the toast with a Session was %q; want it to start %s", pushed, clickable)
		}
		if got, _ := schemeValue(`\shell\open\command`, ""); got != `"`+exe+`" go "%1"` {
			t.Errorf("the scheme's command is %q", got)
		}
		if got, ok := schemeValue("", "URL Protocol"); !ok || got != "" {
			t.Errorf("URL Protocol is %q (there: %v); want an empty value", got, ok)
		}
		if got, _ := schemeValue("", ""); got != "URL:AgentBell" {
			t.Errorf("the scheme's name is %q; want URL:AgentBell", got)
		}
		if got := desktop.SchemeState(); got != "registered" {
			t.Errorf("after the toast the scheme is %q; want registered", got)
		}

		// Without a Session: no click action.
		n.Session = ""
		if err := toast.Show(t.Context(), n); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(pushed[1], "<toast><visual>") {
			t.Errorf("the toast without a Session was %q; want a plain <toast>", pushed[1])
		}

		// The program moved: the command is rewritten with the next toast.
		exe = `D:\Tools\agentbell.exe`
		if got := desktop.SchemeState(); !strings.HasPrefix(got, "registered for another program") {
			t.Errorf("after the move the scheme is %q; want registered for another program", got)
		}
		n.Session = session
		if err := toast.Show(t.Context(), n); err != nil {
			t.Fatal(err)
		}
		if got, _ := schemeValue(`\shell\open\command`, ""); got != `"`+exe+`" go "%1"` {
			t.Errorf("after the move the command is %q", got)
		}

		// Windows PowerShell's toast carries the same attributes.
		f := fakePrograms(t, `System32\WindowsPowerShell\v1.0\powershell.exe=ok`)
		got := selected(t, "windows", map[string]string{"SystemRoot": f.dir}, noPrograms)
		if len(got) != 2 || got[1].Name() != "PowerShell" {
			t.Fatalf("selected %q; want [toast PowerShell]", names(got))
		}
		if err := got[1].Show(t.Context(), n); err != nil {
			t.Fatal(err)
		}
		runs := f.runs(t)
		if len(runs) != 1 || len(runs[0]) != 4 {
			t.Fatalf("Windows PowerShell ran as %q", runs)
		}
		if script := decodeCommand(t, runs[0][3]); !strings.Contains(script, "$xml.LoadXml('"+clickable+"<visual>") {
			t.Errorf("the PowerShell toast isn't clickable:\n%s", script)
		}

		// RemoveAppRegistration takes the scheme out with the app ID.
		if err := desktop.RemoveAll(testAppID); err != nil {
			t.Fatal(err)
		}
		if _, ok := schemeValue("", ""); ok {
			t.Error("the scheme is still there after the removal")
		}
		if _, ok := displayName(t); ok {
			t.Error("the app ID is still there after the removal")
		}
		if err := desktop.RemoveAll(testAppID); err != nil {
			t.Errorf("a second removal: %v; want nil", err)
		}
	})
}

// The activator's class under a key of the tests' own.
const testClassKey = `Software\AgentBell-test\Classes\CLSID\` + desktop.ActivatorCLSID

func value(path, name string) (string, bool) {
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer key.Close()
	v, _, err := key.GetStringValue(name)
	return v, err == nil
}

func TestActivatedToast(t *testing.T) {
	t.Run("SPEC-Alert-001-AC-66 a toast with a Session hands its click to AgentBell's activator, which runs this program's go when nothing serves it", func(t *testing.T) {
		exe := `C:\Program Files\AgentBell\agentbell.exe`
		t.Cleanup(desktop.SetScheme(testSchemeKey, func() (string, error) { return exe, nil }))
		t.Cleanup(desktop.SetActivatorKey(testClassKey))
		t.Cleanup(func() {
			_ = desktop.RemoveAll(testAppID)
			for _, k := range []string{`Software\AgentBell-test\Classes\CLSID`, `Software\AgentBell-test\Classes`, `Software\AgentBell-test`} {
				_ = registry.DeleteKey(registry.CURRENT_USER, k)
			}
		})
		var pushed []string
		toast := desktop.NewToast(testAppID, func(_, xml string) error { pushed = append(pushed, xml); return nil })
		n := desktop.Notification{Key: "claude-code-3fa9c2e1", Title: "Claude Code · shop: needs your input", Body: "Allow?", Session: "0123456789abcdef"}
		if err := toast.Show(t.Context(), n); err != nil {
			t.Fatal(err)
		}
		const want = `<toast launch="agentbell:go?session=0123456789abcdef" activationType="foreground"><visual>`
		if len(pushed) != 1 || !strings.HasPrefix(pushed[0], want) {
			t.Fatalf("the toast was %q; want it to start %s", pushed, want)
		}
		if got, _ := value(`Software\Classes\AppUserModelId\`+testAppID, "CustomActivator"); got != desktop.ActivatorCLSID {
			t.Errorf("CustomActivator is %q", got)
		}
		if got, _ := value(testClassKey+`\LocalServer32`, ""); got != `"`+exe+`" go` {
			t.Errorf("LocalServer32 is %q", got)
		}
		if got, _ := schemeValue(`\shell\open\command`, ""); got != `"`+exe+`" go "%1"` {
			t.Errorf("the URL scheme, still registered for other ways in, is %q", got)
		}
		// Without a Session: nothing to click, and nothing registered for it.
		n.Session = ""
		if err := toast.Show(t.Context(), n); err != nil || !strings.HasPrefix(pushed[1], "<toast><visual>") {
			t.Fatalf("the toast without a Session was %q (%v)", pushed[1], err)
		}
		// The program moved: the class's command follows with the next toast.
		exe = `D:\Tools\agentbell.exe`
		n.Session = "0123456789abcdef"
		if err := toast.Show(t.Context(), n); err != nil {
			t.Fatal(err)
		}
		if got, _ := value(testClassKey+`\LocalServer32`, ""); got != `"`+exe+`" go` {
			t.Errorf("after the move LocalServer32 is %q", got)
		}
		if err := desktop.RemoveAll(testAppID); err != nil {
			t.Fatal(err)
		}
		if _, ok := value(testClassKey+`\LocalServer32`, ""); ok {
			t.Error("the class is still registered after the removal")
		}
		if err := desktop.RemoveAll(testAppID); err != nil {
			t.Errorf("a second removal: %v", err)
		}
	})
}

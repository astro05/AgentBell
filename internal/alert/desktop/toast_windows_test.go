// SPDX-License-Identifier: MIT

package desktop_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"

	"github.com/astro05/AgentBell/internal/alert/desktop"
)

// An app ID of the tests' own: the real one may be in use on this machine.
const testAppID = "astro05.AgentBell.Test"

const testAppKey = `Software\Classes\AppUserModelId\` + testAppID

// displayName reads the app ID's DisplayName; ok is false when the key isn't there.
func displayName(t *testing.T) (name string, ok bool) {
	t.Helper()
	key, err := registry.OpenKey(registry.CURRENT_USER, testAppKey, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer key.Close()
	name, _, err = key.GetStringValue("DisplayName")
	if err != nil {
		t.Fatalf("the app ID's key has no DisplayName: %v", err)
	}
	return name, true
}

func toastFallsBack(t *testing.T) {
	if err := desktop.RemoveRegistration(testAppID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = desktop.RemoveRegistration(testAppID) })

	type pushed struct{ appID, xml string }
	var pushes []pushed
	var pushErr error
	toast := desktop.NewToast(testAppID, func(appID, xml string) error {
		pushes = append(pushes, pushed{appID, xml})
		return pushErr
	})
	powershell := func(behaviour string) (desktop.Notifier, fakes) {
		f := fakePrograms(t, `System32\WindowsPowerShell\v1.0\powershell.exe=`+behaviour)
		got := selected(t, "windows", map[string]string{"SystemRoot": f.dir}, noPrograms)
		if len(got) != 2 || got[1].Name() != "PowerShell" {
			t.Fatalf("selected %q; want [toast PowerShell]", names(got))
		}
		return got[1], f
	}
	working, ran := powershell("ok")
	n := desktop.Notification{AgentID: "codex", Title: "Codex: needs your input", Body: `Allow <b>"rm"</b> & more?`}

	// The first notification registers the app ID.
	got := desktop.Show(t.Context(), []desktop.Notifier{toast, working}, n)
	if got.Outcome != "notification-shown:toast" || got.Notifier != "toast" || got.Code != "" {
		t.Errorf("the first notification: %+v; want it shown as a toast", got)
	}
	if name, ok := displayName(t); !ok || name != "AgentBell" {
		t.Errorf("after the first notification the app ID's DisplayName is %q (key there: %v); want AgentBell", name, ok)
	}
	const wantXML = `<toast><visual><binding template="ToastGeneric"><text>Codex: needs your input</text><text>Allow &lt;b&gt;&#34;rm&#34;&lt;/b&gt; &amp; more?</text></binding></visual><audio silent="true"/></toast>`
	if want := []pushed{{testAppID, wantXML}}; !slices.Equal(pushes, want) {
		t.Errorf("the toast was pushed as\n%+v\nwant\n%+v", pushes, want)
	}

	// The second finds it, and leaves it as it is: a user may have renamed it.
	key, err := registry.OpenKey(registry.CURRENT_USER, testAppKey, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	if err := key.SetStringValue("DisplayName", "Renamed"); err != nil {
		t.Fatal(err)
	}
	key.Close()
	if got := desktop.Show(t.Context(), []desktop.Notifier{toast, working}, n); got.Outcome != "notification-shown:toast" {
		t.Errorf("the second notification: %+v; want it shown as a toast", got)
	}
	if name, _ := displayName(t); name != "Renamed" {
		t.Errorf("after the second notification the DisplayName is %q; want it not rewritten", name)
	}
	if len(ran.runs(t)) != 0 {
		t.Errorf("Windows PowerShell ran (%q) while the toast worked; want it not started", ran.runs(t))
	}

	// The toast fails: Windows PowerShell shows the notification.
	pushErr = errors.New("the notification platform is not available")
	got = desktop.Show(t.Context(), []desktop.Notifier{toast, working}, n)
	if got.Outcome != "notification-shown:PowerShell" || got.Notifier != "PowerShell" || got.Code != "" {
		t.Errorf("the toast fails: %+v; want the notification shown with PowerShell", got)
	}
	if runs := ran.runs(t); len(runs) != 1 || len(runs[0]) != 4 || !slices.Equal(runs[0][:3], []string{"-NoProfile", "-NonInteractive", "-EncodedCommand"}) {
		t.Errorf("Windows PowerShell ran as %q; want once, as -NoProfile -NonInteractive -EncodedCommand <base64>", runs)
	} else if script := decodeCommand(t, runs[0][3]); !strings.Contains(script, "$toast.Group = 'agentbell'") || !strings.Contains(script, "$toast.Tag = $tag") {
		t.Errorf("the script doesn't give the toast its tag and group:\n%s", script)
	}

	// Both fail.
	failing, _ := powershell("fail")
	got = desktop.Show(t.Context(), []desktop.Notifier{toast, failing}, n)
	if got.Outcome != "notification-failed" || got.Notifier != "" || got.Code != "E_NOTIFIER" || got.Err == nil {
		t.Errorf("both fail: %+v; want notification-failed with E_NOTIFIER and its cause", got)
	}
	// No usable notifier is the same failure.
	if got = desktop.Show(t.Context(), nil, n); got.Outcome != "notification-failed" || got.Code != "E_NOTIFIER" {
		t.Errorf("no notifier: %+v; want notification-failed with E_NOTIFIER", got)
	}
}

func removesRegistration(t *testing.T) {
	toast := desktop.NewToast(testAppID, func(string, string) error { return nil })
	if err := toast.Show(t.Context(), desktop.Notification{Title: "t", Body: "b"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := displayName(t); !ok {
		t.Fatal("the app ID was not registered")
	}
	for call := 1; call <= 2; call++ {
		if err := desktop.RemoveRegistration(testAppID); err != nil {
			t.Errorf("call %d: %v; want nil", call, err)
		}
		if _, ok := displayName(t); ok {
			t.Errorf("after call %d the app ID's key is still there", call)
		}
	}
}

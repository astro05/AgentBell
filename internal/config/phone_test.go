// SPDX-License-Identifier: MIT

package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPhoneSettings(t *testing.T) {
	t.Run("SPEC-001-AC-66 the phone keys have their defaults, and are set, read and unset like the other keys", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.json")

		c, problems := Load(path)
		want := PhoneSettings{ShowProject: true, Server: "https://ntfy.sh"}
		want.Events.Waiting, want.Events.Error = true, true
		if c.Phone != want || len(problems) != 0 {
			t.Fatalf("no file: Phone = %+v, problems %v; want %+v and none", c.Phone, problems, want)
		}
		keys := []string{"phone.enabled", "phone.channel", "phone.events.done", "phone.events.waiting", "phone.events.error", "phone.showProject", "phone.server"}
		for _, key := range keys {
			if !slices.Contains(Keys(), key) {
				t.Errorf("Keys() = %q; want %s among them", Keys(), key)
			}
		}

		sets := []struct {
			key, value string
			got        func(Config) any
			want       any
		}{
			{"phone.enabled", "true", func(c Config) any { return c.Phone.Enabled }, true},
			{"phone.events.done", "true", func(c Config) any { return c.Phone.Events.Done }, true},
			{"phone.showProject", "false", func(c Config) any { return c.Phone.ShowProject }, false},
			{"phone.server", "https://ntfy.example.org/", func(c Config) any { return c.Phone.Server }, "https://ntfy.example.org"},
			{"phone.channel", "my-own_topic1", func(c Config) any { return c.Phone.Channel }, "my-own_topic1"},
		}
		for _, s := range sets {
			if err := Set(path, s.key, s.value); err != nil {
				t.Fatalf("Set %s %s: %v", s.key, s.value, err)
			}
			c, problems := Load(path)
			if got := s.got(c); got != s.want || len(problems) != 0 {
				t.Errorf("after Set %s %s: loaded %v, problems %v; want %v", s.key, s.value, got, problems, s.want)
			}
			if _, err := Get(c, s.key); err != nil {
				t.Errorf("Get %s: %v", s.key, err)
			}
		}
		for _, s := range sets {
			if err := Unset(path, s.key); err != nil {
				t.Fatalf("Unset %s: %v", s.key, err)
			}
		}
		if c, problems = Load(path); c.Phone != want || len(problems) != 0 {
			t.Errorf("after the unsets: Phone = %+v, problems %v; want the defaults", c.Phone, problems)
		}
	})

	t.Run("SPEC-001-AC-67 the Channel name is masked by MaskChannel, Get and Settings", func(t *testing.T) {
		masks := map[string]string{
			"ab-7f3k-9q2x-w4m8": "ab-7f3k-••••-••••",
			"my-own_topic1":     "my-o••••",
			"12345678":          "••••",
			"abc":               "••••",
			"":                  "",
		}
		for name, want := range masks {
			if got := MaskChannel(name); got != want {
				t.Errorf("MaskChannel(%q) = %q; want %q", name, got, want)
			}
		}

		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(`{"phone": {"channel": "ab-7f3k-9q2x-w4m8"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		c, _ := Load(path)
		if c.Phone.Channel != "ab-7f3k-9q2x-w4m8" {
			t.Fatalf("Phone.Channel = %q; want the name in full", c.Phone.Channel)
		}
		if v, err := Get(c, "phone.channel"); v != "ab-7f3k-••••-••••" || err != nil {
			t.Errorf("Get phone.channel = %v (%v); want the masked name", v, err)
		}
		var listed *Setting
		for _, s := range c.Settings() {
			if strings.Contains(strings.ToLower(s.Key+" "+toText(s.Value)), "9q2x") {
				t.Errorf("Settings() shows the name in full: %+v", s)
			}
			if s.Key == "phone.channel" {
				listed = &s
			}
		}
		if listed == nil || listed.Value != "ab-7f3k-••••-••••" || listed.Source != SourceFile {
			t.Errorf("Settings() lists phone.channel as %+v; want the masked name from the file", listed)
		}
		// Without a name in the file there is nothing to list: the key has no default.
		none, _ := Load(filepath.Join(t.TempDir(), "none.json"))
		for _, s := range none.Settings() {
			if s.Key == "phone.channel" {
				t.Errorf("Settings() lists phone.channel without a name: %+v", s)
			}
		}
	})

	t.Run("SPEC-001-AC-68 values the phone keys can't take are refused, a bad file falls back, and PhoneWants follows the settings", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.json")
		// Any write fails: a folder stands where the temporary file would be made.
		if err := os.Mkdir(fmt.Sprintf("%s.tmp-%d", path, os.Getpid()), 0o700); err != nil {
			t.Fatal(err)
		}
		long := strings.Repeat("a", 65)
		refused := [][2]string{
			{"phone.server", "ftp://x"}, {"phone.server", "ntfy.sh"}, {"phone.server", "https://"},
			{"phone.server", "https://u:p@ntfy.sh"}, {"phone.server", "https://ntfy.sh/topic"}, {"phone.server", "https://ntfy.sh?x=1"}, {"phone.server", "https://ntfy.sh:99999"}, {"phone.server", "https://ntfy.sh:0"},
			{"phone.channel", "has space"}, {"phone.channel", "a/b"}, {"phone.channel", ""}, {"phone.channel", long},
			{"phone.enabled", "maybe"},
		}
		for _, r := range refused {
			err := Set(path, r[0], r[1])
			var e *Error
			if !errors.As(err, &e) || e.Code != CodeValue {
				t.Errorf("Set %s %q = %v; want %s", r[0], r[1], err, CodeValue)
			}
		}

		path = filepath.Join(t.TempDir(), "config.json")
		for _, ok := range [][2]string{{"phone.server", "http://192.168.1.5:8080"}, {"phone.channel", long[:64]}} {
			if err := Set(path, ok[0], ok[1]); err != nil {
				t.Errorf("Set %s %q: %v; want it taken", ok[0], ok[1], err)
			}
		}

		bad := `{"phone": {"enabled": "yes", "channel": "a b", "server": "ftp://x", "events": {"done": 1, "other": true}, "other": 1}}`
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		c, problems := Load(path)
		var got []string
		for _, p := range problems {
			got = append(got, p.Key+" "+p.Code)
		}
		slices.Sort(got)
		wantProblems := []string{
			"phone.channel E_CONFIG_VALUE", "phone.enabled E_CONFIG_VALUE", "phone.events.done E_CONFIG_VALUE",
			"phone.events.other E_CONFIG_KEY", "phone.other E_CONFIG_KEY", "phone.server E_CONFIG_VALUE",
		}
		if !slices.Equal(got, wantProblems) {
			t.Errorf("bad file: problems %q; want %q", got, wantProblems)
		}
		// The server is the one setting with no fallback: a server the user chose and mistyped
		// must not become the public one.
		if c.Phone.Enabled || c.Phone.Channel != "" || c.Phone.Server != "" || c.Phone.Events.Done {
			t.Errorf("bad file: Phone = %+v; want the defaults, and no server", c.Phone)
		}
		for _, event := range []string{"done", "waiting", "error"} {
			if c.PhoneWants(event) {
				t.Errorf("bad file: PhoneWants(%s) is true", event)
			}
		}

		c.Phone.Enabled, c.Phone.Channel = true, "ab-7f3k-9q2x-w4m8"
		if c.PhoneWants("waiting") {
			t.Error("with a server that can't be used: PhoneWants(waiting) is true")
		}
		c.Phone.Server = DefaultPhoneServer
		wants := map[string]bool{"waiting": true, "error": true, "done": false, "running": false, "": false}
		for event, want := range wants {
			if got := c.PhoneWants(event); got != want {
				t.Errorf("on, with a name: PhoneWants(%q) = %v; want %v", event, got, want)
			}
		}
		c.Phone.Channel = ""
		if c.PhoneWants("waiting") {
			t.Error("without a name: PhoneWants(waiting) is true")
		}
	})
}

func toText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

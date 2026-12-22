// SPDX-License-Identifier: MIT

package phone_test

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/config"
	"github.com/astro05/AgentBell/internal/doctor"
	"github.com/astro05/AgentBell/internal/phone"
)

func lastOf(items []doctor.Item) doctor.Item { return items[len(items)-1] }

// envOf is envWith for a config file that has problems.
func envOf(t *testing.T, text string) cli.Env {
	t.Helper()
	m := &machine{}
	m.write(t, text)
	c, _ := config.Load(m.configFile(t))
	return cli.Env{Config: c, Build: cli.BuildInfo{Version: "9.9.9"}, Now: time.Now}
}

func TestDoctorSection(t *testing.T) {
	t.Run("SPEC-Alert-002-AC-17 off is one line, and nothing is sent", func(t *testing.T) {
		for _, config := range []string{`{}`, `{"phone": {"channel": "ab-7f3k-9q2x-w4m8"}}`} {
			p := phone.New(phone.Deps{Do: func(context.Context, string, string, []byte, string) (int, error) {
				t.Errorf("with Phone alerts off the doctor reached the network (%s)", config)
				return 0, nil
			}})
			section := p.DoctorSection(envWith(t, config))
			want := []doctor.Item{{Label: "Phone alerts", Value: "off", Status: doctor.StatusInfo, Hint: "agentbell phone on"}}
			if got := section.Check(context.Background()); section.Title() != "Phone" || !reflect.DeepEqual(got, want) {
				t.Errorf("%s: section %q\n got %+v\nwant %+v", config, section.Title(), got, want)
			}
		}
	})

	t.Run("SPEC-Alert-002-AC-18 on: the masked name, the server, the Events, and whether the server answers", func(t *testing.T) {
		s, g := server(t, http.StatusOK, nil)
		p := phone.New(phone.Deps{}) // the real Do
		items := p.DoctorSection(envWith(t, phoneConfig(s.URL, ""))).Check(context.Background())
		want := []doctor.Item{
			{Label: "Phone alerts", Value: "on", Status: doctor.StatusOK},
			{Label: "Channel name", Value: "ab-7f3k-••••-••••", Status: doctor.StatusInfo},
			{Label: "Server", Value: s.URL, Status: doctor.StatusInfo},
			{Label: "Events", Value: "waiting, error", Status: doctor.StatusInfo},
			{Label: "Server reachable", Value: "yes", Status: doctor.StatusOK},
		}
		if !reflect.DeepEqual(items, want) {
			t.Errorf("the section:\n got %+v\nwant %+v", items, want)
		}
		if g.count() != 1 || g.requests[0].Method != http.MethodGet || g.requests[0].URL.Path != "/v1/health" {
			t.Errorf("the health check: %d requests", g.count())
		}

		url := s.URL
		s.Close()
		items = p.DoctorSection(envWith(t, phoneConfig(url, ""))).Check(context.Background())
		last := items[len(items)-1]
		if last.Label != "Server reachable" || !strings.HasPrefix(last.Value, "no: ") || !strings.HasSuffix(last.Value, "(E_PHONE_SEND)") ||
			last.Status != doctor.StatusWarn || last.Hint == "" {
			t.Errorf("a stopped server: %+v", last)
		}

		// No name, and no Event: both are warnings with what to do.
		m := &machine{}
		bare := phone.New(m.deps()).DoctorSection(envWith(t, `{"phone": {"enabled": true, "events": {"waiting": false, "error": false}}}`)).Check(context.Background())
		if got, want := bare[1], (doctor.Item{Label: "Channel name", Value: "none yet", Status: doctor.StatusWarn, Hint: "agentbell phone"}); got != want {
			t.Errorf("no name: %+v; want %+v", got, want)
		}
		if bare[3].Label != "Events" || bare[3].Value != "none" || bare[3].Status != doctor.StatusWarn {
			t.Errorf("no Event: %+v", bare[3])
		}

		// A phone.server in the file that can't be used: nothing is sent anywhere, and the
		// section says so instead of asking the public server.
		unusable := phone.New(phone.Deps{Do: func(context.Context, string, string, []byte, string) (int, error) {
			t.Error("the doctor reached the network with an unusable phone.server")
			return 0, nil
		}})
		broken := envOf(t, `{"phone": {"enabled": true, "channel": "ab-7f3k-9q2x-w4m8", "server": "ntfy.example.org"}}`)
		last = lastOf(unusable.DoctorSection(broken).Check(context.Background()))
		if last.Label != "Server" || last.Status != doctor.StatusWarn || !strings.Contains(last.Hint, "agentbell config set phone.server") {
			t.Errorf("an unusable server: %+v", last)
		}
		if outcome, code := unusable.Alert(context.Background(), broken, phone.Waiting, "Codex", "api"); outcome != "phone-failed" || code != "E_PHONE_SERVER" {
			t.Errorf("Alert with an unusable server: %s %s; want phone-failed E_PHONE_SERVER", outcome, code)
		}

		for _, item := range append(items, bare...) {
			if strings.Contains(item.Value+item.Hint, "9q2x") {
				t.Errorf("the full name is in %+v", item)
			}
		}
	})
}

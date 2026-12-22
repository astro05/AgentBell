// SPDX-License-Identifier: MIT

package phone

import (
	"context"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/config"
	"github.com/astro05/AgentBell/internal/doctor"
)

// healthWait is how long the doctor waits for the server: inside the 2 s a section has.
const healthWait = 1500 * time.Millisecond

// healthPath is where an ntfy server says that it is up.
const healthPath = "/v1/health"

// DoctorSection returns the Phone section of `agentbell doctor` (D12). With Phone alerts off it
// has one line and reaches no network (INV-06). The Channel name is masked in it (INV-03).
func (p *Phone) DoctorSection(env cli.Env) doctor.Section {
	return doctor.Func("Phone", func(ctx context.Context) []doctor.Item {
		s := env.Config.Phone
		if !s.Enabled {
			return []doctor.Item{{Label: "Phone alerts", Value: "off", Status: doctor.StatusInfo, Hint: commandOn}}
		}
		items := []doctor.Item{{Label: "Phone alerts", Value: "on", Status: doctor.StatusOK}}
		if s.Channel == "" {
			items = append(items, doctor.Item{Label: labelName, Value: "none yet", Status: doctor.StatusWarn, Hint: commandShow})
		} else {
			items = append(items, doctor.Item{Label: labelName, Value: config.MaskChannel(s.Channel), Status: doctor.StatusInfo})
		}
		if s.Server == "" {
			return append(items, doctor.Item{
				Label: "Server", Value: "phone.server can't be used: no Phone alert is sent", Status: doctor.StatusWarn,
				Hint: "agentbell config set phone.server " + config.DefaultPhoneServer,
			})
		}
		items = append(items, doctor.Item{Label: "Server", Value: s.Server, Status: doctor.StatusInfo})
		events := doctor.Item{Label: "Events", Value: eventNames(s), Status: doctor.StatusInfo}
		if !s.Events.Done && !s.Events.Waiting && !s.Events.Error {
			events.Status = doctor.StatusWarn
			events.Hint = "agentbell config set phone.events.waiting true"
		}
		items = append(items, events)
		return append(items, p.reachable(ctx, env, s.Server))
	})
}

// reachable asks the server whether it is up, and gives the line that says so.
func (p *Phone) reachable(ctx context.Context, env cli.Env, server string) doctor.Item {
	ctx, cancel := context.WithTimeout(ctx, healthWait)
	defer cancel()
	status, err := p.deps.Do(ctx, "GET", server+healthPath, nil, userAgent(env))
	failed := outcomeOf(status, err, server)
	if failed == nil {
		return doctor.Item{Label: "Server reachable", Value: "yes", Status: doctor.StatusOK}
	}
	return doctor.Item{
		Label:  "Server reachable",
		Value:  "no: " + failed.Error(),
		Status: doctor.StatusWarn,
		Hint:   "check the network, or the address in phone.server",
	}
}

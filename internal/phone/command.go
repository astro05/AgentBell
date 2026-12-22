// SPDX-License-Identifier: MIT

package phone

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"strings"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/cli/ui"
	"github.com/astro05/AgentBell/internal/config"
)

// The arguments of `phone`.
const (
	argOn         = "on"
	argOff        = "off"
	argTest       = "test"
	argRegenerate = "regenerate"
	argWindow     = "window"
)

// arguments are the ones a typo is compared with: off before on, so that "of" is "off".
var arguments = []string{argOff, argOn, argTest, argRegenerate}

// What the commands say, and what the tests and the specs quote.
const (
	textOn          = "Phone alerts are on."
	textOff         = "Phone alerts are off"
	textKept        = "Kept the Channel name."
	textSubscribe   = "Subscribe to the new name on your phone; the old one is no longer used."
	askRegenerate   = "The phone stops getting alerts until you subscribe to the new name. Make a new Channel name?"
	askArrived      = "Did the test alert arrive on your phone?"
	commandOn       = "agentbell phone on"
	commandOff      = "agentbell phone off"
	commandTest     = "agentbell phone test"
	commandShow     = "agentbell phone"
	commandNew      = "agentbell phone regenerate"
	commandDoctor   = "agentbell doctor"
	flagNoTest      = "--no-test"
	flagYes         = "--yes"
	reportSchema    = 1
	testNotSent     = "the test alert could not be sent: "
	exitFailure     = 1
	labelName       = "Channel name"
	valueTrue       = "true"
	valueFalse      = "false"
	eventsSeparator = ", "
)

// report is the `phone --json` document; the field order is the contract (§3.1).
type report struct {
	SchemaVersion int          `json:"schemaVersion"`
	Enabled       bool         `json:"enabled"`
	Channel       string       `json:"channel"`
	Server        string       `json:"server"`
	Events        reportEvents `json:"events"`
	ShowProject   bool         `json:"showProject"`
}

type reportEvents struct {
	Done    bool `json:"done"`
	Waiting bool `json:"waiting"`
	Error   bool `json:"error"`
}

// flags are the flags of `phone`, each of which goes with one of its forms.
type flags struct {
	json, pause, noTest, yes, on bool
}

func (p *Phone) command() cli.Command {
	var f flags
	return cli.Command{
		Name:    "phone",
		Group:   cli.GroupAlerts,
		Summary: "Get Alerts on your phone, through the ntfy app",
		Usage: `Usage: agentbell phone [--json] [--pause]
       agentbell phone on [--no-test]
       agentbell phone off
       agentbell phone test
       agentbell phone regenerate [--yes]

Phone alerts send a short message to the ntfy app on your phone when an agent
needs your input or stopped on an error. 'agentbell phone' shows your Channel
name, the name you type into the app once, and whether Phone alerts are on.
The name is made on this computer the first time it is needed, and works like
a password: anyone who knows it can read and send your alerts.

  on           turn Phone alerts on and send a test alert
  off          turn them off; the Channel name stays
  test         send a test alert
  regenerate   make a new Channel name; the old one stops working at once

The message names the agent and the project folder, never your code, prompts
or file contents. Settings: phone.events.done (also when an agent finishes),
phone.showProject, phone.server (see 'agentbell config --help').

Flags:
  --json      print one JSON document instead of text (with 'agentbell phone')
  --pause     after the text, wait for Enter (the tray's window on Linux)
  --no-test   with 'on': send no test alert and ask nothing
  --yes       with 'regenerate': don't ask first
`,
		Flags: func(fs *flag.FlagSet) {
			fs.BoolVar(&f.json, "json", false, "")
			fs.BoolVar(&f.pause, "pause", false, "")
			fs.BoolVar(&f.noTest, "no-test", false, "")
			fs.BoolVar(&f.yes, "yes", false, "")
			fs.BoolVar(&f.on, "on", false, "")
		},
		Run: func(ctx context.Context, env cli.Env, args []string) error {
			form := ""
			if len(args) > 0 {
				form = args[0]
			}
			if len(args) > 1 {
				return cli.ExtraArgument(args[1])
			}
			if err := f.fit(form); err != nil {
				return err
			}
			switch form {
			case "":
				return p.show(env, f)
			case argOn:
				return p.turnOn(ctx, env, f.noTest)
			case argOff:
				return p.turnOff(env)
			case argTest:
				return p.test(ctx, env)
			case argRegenerate:
				return p.newName(env, f.yes)
			case argWindow:
				return p.window(ctx, env, f.on)
			}
			if near := cli.Suggest(form, arguments); near != "" {
				return cli.UsageError(fmt.Sprintf("unknown argument %q%s", form, near))
			}
			return cli.UsageError(fmt.Sprintf("unknown argument %q: 'phone' takes on, off, test or regenerate", form))
		},
	}
}

// fit checks that each flag given goes with form.
func (f flags) fit(form string) error {
	for _, rule := range []struct {
		given      bool
		flag, form string
	}{
		{f.json, "--json", ""},
		{f.pause, "--pause", ""},
		{f.noTest, flagNoTest, argOn},
		{f.yes, flagYes, argRegenerate},
		{f.on, "--on", argWindow},
	} {
		if rule.given && rule.form != form {
			with := "'agentbell phone " + rule.form + "'"
			if rule.form == "" {
				with = "'agentbell phone' alone"
			}
			return cli.UsageError(rule.flag + " goes with " + with)
		}
	}
	if f.json && f.pause {
		return cli.UsageError("--pause goes with the text, not --json")
	}
	return nil
}

// show is `agentbell phone`: the Channel name, made if there is none, the steps, and whether
// Phone alerts are on. It sends nothing.
func (p *Phone) show(env cli.Env, f flags) error {
	name, err := p.ensureChannel(env)
	if err != nil {
		return err
	}
	settings := env.Config.Phone
	if f.json {
		doc, err := json.Marshal(report{
			SchemaVersion: reportSchema,
			Enabled:       settings.Enabled,
			Channel:       name,
			Server:        settings.Server,
			Events:        reportEvents{settings.Events.Done, settings.Events.Waiting, settings.Events.Error},
			ShowProject:   settings.ShowProject,
		})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(env.Stdout, string(doc))
		return err
	}
	st := env.Style()
	var b strings.Builder
	b.WriteString(st.Heading("Phone alerts") + "\n\n")
	b.WriteString(nameAndSteps(st, name, settings.Server))
	b.WriteString("\n")
	if settings.Enabled {
		fmt.Fprintf(&b, "%s Phone alerts are on, for: %s\n", st.Mark(ui.MarkOK), eventNames(settings))
		fmt.Fprintf(&b, "%s %s   turn them off\n", st.Mark(ui.MarkFix), commandOff)
	} else {
		fmt.Fprintf(&b, "%s %s\n", st.Mark(ui.MarkNone), textOff)
		fmt.Fprintf(&b, "%s %s   turn them on and send a test alert\n", st.Mark(ui.MarkFix), commandOn)
	}
	fmt.Fprintf(&b, "%s %s   make a new name; the old one stops working\n", st.Mark(ui.MarkFix), commandNew)
	if _, err := fmt.Fprint(env.Stdout, b.String()); err != nil {
		return err
	}
	if f.pause && cli.StdinIsTerminal(env.Stdin) {
		// The window the Tray opened stays until the user has read it (D10).
		_, _ = fmt.Fprintln(env.Stdout, st.Dim("Press Enter to close."))
		_, _ = bufio.NewReader(env.Stdin).ReadString('\n')
	}
	return nil
}

// turnOn is `agentbell phone on` (D8).
func (p *Phone) turnOn(ctx context.Context, env cli.Env, noTest bool) error {
	name, err := p.ensureChannel(env)
	if err != nil {
		return err
	}
	if err := set(env, config.PhoneEnabledKey, valueTrue); err != nil {
		return err
	}
	st := env.Style()
	fmt.Fprint(env.Stdout, nameAndSteps(st, name, env.Config.Phone.Server)+"\n")
	later := fmt.Sprintf("%s %s\n%s %s   send a test alert\n", st.Mark(ui.MarkOK), textOn, st.Mark(ui.MarkFix), commandTest)
	if noTest {
		fmt.Fprint(env.Stdout, later)
		return nil
	}
	if env.Answerable() {
		send, err := env.Confirm("Is the ntfy app subscribed to "+name+"? Send a test alert now?", flagNoTest)
		if err != nil {
			return err
		}
		if !send {
			fmt.Fprint(env.Stdout, later)
			return nil
		}
	}
	if failed := p.send(ctx, env, name, Test, "", ""); failed != nil {
		// Q2: Phone alerts stay on; the user is told why the test didn't go.
		return notSent(failed)
	}
	fmt.Fprintf(env.Stdout, "%s A test alert was sent to this name.\n", st.Mark(ui.MarkOK))
	if env.Answerable() {
		arrived, err := env.Confirm(askArrived, flagNoTest)
		if err != nil {
			return err
		}
		if !arrived {
			fmt.Fprintf(env.Stdout, "%s Phone alerts are on, but the test alert didn't arrive. Check:\n", st.Mark(ui.MarkWarn))
			fmt.Fprintf(env.Stdout, "  - the name in the ntfy app is exactly %s\n", name)
			fmt.Fprintln(env.Stdout, "  - notifications are allowed for the ntfy app on your phone")
			fmt.Fprintf(env.Stdout, "  - %s says the server is reachable\n", commandDoctor)
			return nil
		}
	}
	fmt.Fprintf(env.Stdout, "%s %s\n", st.Mark(ui.MarkOK), textOn)
	return nil
}

// turnOff is `agentbell phone off`: the Channel name stays.
func (p *Phone) turnOff(env cli.Env) error {
	if err := set(env, config.PhoneEnabledKey, valueFalse); err != nil {
		return err
	}
	st := env.Style()
	fmt.Fprintf(env.Stdout, "%s %s. The Channel name is kept.\n", st.Mark(ui.MarkOK), textOff)
	return nil
}

// test is `agentbell phone test`.
func (p *Phone) test(ctx context.Context, env cli.Env) error {
	name, err := p.ensureChannel(env)
	if err != nil {
		return err
	}
	if failed := p.send(ctx, env, name, Test, "", ""); failed != nil {
		return notSent(failed)
	}
	st := env.Style()
	fmt.Fprintf(env.Stdout, "%s A test alert was sent to %s.\n", st.Mark(ui.MarkOK), config.MaskChannel(name))
	if !env.Config.Phone.Enabled {
		fmt.Fprintf(env.Stdout, "%s %s\n%s %s   turn them on\n", st.Mark(ui.MarkNone), textOff, st.Mark(ui.MarkFix), commandOn)
	}
	return nil
}

// newName is `agentbell phone regenerate`.
func (p *Phone) newName(env cli.Env, yes bool) error {
	if !yes {
		sure, err := env.Confirm(askRegenerate, flagYes)
		if err != nil {
			return err
		}
		if !sure {
			_, err := fmt.Fprintln(env.Stdout, textKept)
			return err
		}
	}
	name, err := p.regenerate(env, env.Config.Phone.Channel)
	if err != nil {
		return err
	}
	st := env.Style()
	fmt.Fprintf(env.Stdout, "%s %s\n\n", st.Mark(ui.MarkOK), textSubscribe)
	_, err = fmt.Fprint(env.Stdout, nameAndSteps(st, name, env.Config.Phone.Server))
	return err
}

// notSent is a failed test alert as the shell shows it: exit 1, the reason and the code, never
// the Channel name (INV-03).
func notSent(failed *failure) error {
	return &cli.Error{Code: failed.code, Exit: exitFailure, Message: testNotSent + failed.reason}
}

// nameAndSteps is the Channel name in full with the steps under it.
func nameAndSteps(st ui.Style, name, server string) string {
	return fmt.Sprintf("  %s   %s\n\n%s", labelName, st.Bold(name), indent(Steps(server)))
}

// Steps are the three steps that get the Channel name into the ntfy app (§3.1). A server other
// than the default is named in the second.
func Steps(server string) string {
	second := "2. In the app, tap + and type this name."
	if server != "" && server != config.DefaultPhoneServer {
		second = "2. In the app, tap + and type this name, and set the server to " + server + "."
	}
	return "1. Install the ntfy app on your phone (Android or iPhone).\n" +
		second + "\n" +
		"3. Keep the name to yourself: anyone who knows it can read and send your alerts.\n"
}

// indent puts two spaces before each line of text.
func indent(text string) string {
	var b strings.Builder
	for line := range strings.Lines(text) {
		b.WriteString("  " + line)
	}
	return b.String()
}

// eventNames are the Events a Phone alert is sent for, by name; "none" when there is none.
func eventNames(s config.PhoneSettings) string {
	var names []string
	if s.Events.Done {
		names = append(names, string(Done))
	}
	if s.Events.Waiting {
		names = append(names, string(Waiting))
	}
	if s.Events.Error {
		names = append(names, string(Error))
	}
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, eventsSeparator)
}

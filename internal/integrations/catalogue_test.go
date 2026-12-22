// SPDX-License-Identifier: MIT

package integrations_test

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
	"github.com/pelletier/go-toml/v2"
	"github.com/tailscale/hujson"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/integrations"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

func TestCatalogue(t *testing.T) {
	t.Run("SPEC-Integrations-001-AC-43 an Agent ID in another case is refused, with the right one named", func(t *testing.T) {
		home := t.TempDir()
		s := setup.New(setup.Deps{
			Integrations: integrations.All(),
			System:       func(cli.Env) setup.System { return system(home, nil) },
			Hook:         func(cli.Env, setup.System) setup.HookCommand { return setup.HookCommand{Exe: goldenExe} },
		})
		for _, command := range []string{"setup", "uninstall"} {
			var stdout, stderr bytes.Buffer
			exit := cli.Run(context.Background(), s.Commands(), []string{command, "--agents", "Claude-Code", "--yes"}, cli.Env{
				Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr,
				Getenv: func(string) string { return "" },
			})
			if exit != 2 || !strings.Contains(stderr.String(), `did you mean "claude-code"?`) || !strings.Contains(stderr.String(), "(E_USAGE)") || stdout.Len() != 0 {
				t.Errorf("%s --agents Claude-Code: exit %d, stdout %q, stderr %q; want 2, nothing, and E_USAGE suggesting claude-code", command, exit, stdout.String(), stderr.String())
			}
		}
	})
}

// The catalogue of §3.1, in its order: ID, name and tier.
var catalogue = []struct {
	id, name string
	tier     setup.Tier
}{
	{"claude-code", "Claude Code", setup.TierMust},
	{"codex", "Codex", setup.TierMust},
	{"gemini-cli", "Gemini CLI", setup.TierMust},
	{"antigravity-cli", "Antigravity", setup.TierMust},
	{"copilot-cli", "GitHub Copilot", setup.TierMust},
	{"opencode", "OpenCode", setup.TierMust},
	{"grok-build", "Grok Build", setup.TierMust},
	{"qwen-code", "Qwen Code", setup.TierShould},
	{"kimi-code", "Kimi Code", setup.TierShould},
	{"auggie", "Augment Auggie", setup.TierShould},
	{"devin", "Devin", setup.TierShould},
	{"kiro", "Kiro", setup.TierShould},
	{"vibe", "Mistral Vibe", setup.TierShould},
	{"aider", "Aider", setup.TierShould},
	{"cline", "Cline", setup.TierShould},
	{"amp", "Amp", setup.TierShould},
	{"roo-code", "Roo Code", setup.TierUnsupported},
	{"zed", "Zed", setup.TierUnsupported},
}

// The Integrations whose Hooks are argv (D3), and the plugins.
var (
	argvForm = []string{"claude-code", "copilot-cli", "auggie"}
	plugins  = []string{"opencode", "amp"}
)

// installed is every supported Integration's changes for an empty HOME in which Grok Build's two
// parts are found, and that HOME.
func installed(t *testing.T) (home string, changes map[string][]edit.Change) {
	t.Helper()
	return installedWith(t, "", setup.HookCommand{Exe: goldenExe})
}

// installedWith is installed for the OS goos ("": the one of system) and the Hook command cmd.
func installedWith(t *testing.T, goos string, cmd setup.HookCommand) (home string, changes map[string][]edit.Change) {
	t.Helper()
	home = t.TempDir()
	put(t, home, map[string][]byte{".grok/config.toml": []byte("# no settings\n"), ".cursor/argv.json": []byte("{}\n")})
	changes = map[string][]edit.Change{}
	for _, in := range integrations.All() {
		if in.Unsupported() != "" {
			continue
		}
		sys := system(home, nil)
		if goos != "" {
			sys.GOOS = goos
		}
		c, err := in.Install(context.Background(), sys, cmd)
		if err != nil || len(c) == 0 {
			t.Fatalf("%s Install: %v, %d changes; want some", in.AgentID(), err, len(c))
		}
		changes[in.AgentID()] = c
	}
	return home, changes
}

func TestCatalogueRows(t *testing.T) {
	ctx := context.Background()

	t.Run("SPEC-Integrations-001-AC-01 the 18 rows of the catalogue, in order", func(t *testing.T) {
		all := integrations.All()
		if len(all) != len(catalogue) {
			t.Fatalf("All() has %d Integrations; want %d", len(all), len(catalogue))
		}
		pattern := regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
		for i, in := range all {
			want := catalogue[i]
			if in.AgentID() != want.id || in.AgentName() != want.name || in.Tier() != want.tier {
				t.Errorf("row %d is %s, %q, %s; want %s, %q, %s", i+1, in.AgentID(), in.AgentName(), in.Tier(), want.id, want.name, want.tier)
			}
			if !pattern.MatchString(in.AgentID()) {
				t.Errorf("%q isn't an Agent ID", in.AgentID())
			}
			if (in.Unsupported() != "") != (want.tier == setup.TierUnsupported) {
				t.Errorf("%s: Unsupported() is %q", in.AgentID(), in.Unsupported())
			}
		}
	})

	t.Run("SPEC-Integrations-001-AC-04 each Hook's own Event, and its Agent's ID", func(t *testing.T) {
		home, changes := installed(t)
		agentArg := regexp.MustCompile(`--agent[\s",]+([a-z0-9-]+)`)
		for _, in := range integrations.All() {
			if in.Unsupported() != "" {
				continue
			}
			applied(t, changes[in.AgentID()])
			st := in.Check(ctx, system(home, nil), setup.HookCommand{Exe: goldenExe})
			if st.State != setup.HookInstalled && st.State != setup.HookNeedsTrust {
				t.Errorf("%s: Check after setup is %q; want installed", in.AgentID(), st.State)
			}
			for e := range st.Events {
				if got, ok := in.Map(alert.HookInput{Event: e}); !ok || got.Event != e {
					t.Errorf("%s: Map of its %s Hook without a payload gives %+v, %v", in.AgentID(), e, got, ok)
				}
			}
			if got, ok := in.Map(alert.HookInput{}); !ok || got.Event != alert.EventDone {
				t.Errorf("%s: Map of a Hook without an Event gives %+v, %v; want done", in.AgentID(), got, ok)
			}
			found := 0
			for _, c := range changes[in.AgentID()] {
				for _, m := range agentArg.FindAllSubmatch(c.After, -1) {
					found++
					if string(m[1]) != in.AgentID() {
						t.Errorf("%s: %s holds a Hook for --agent %s", in.AgentID(), c.Path, m[1])
					}
				}
			}
			if found == 0 {
				t.Errorf("%s: no Hook names an Agent", in.AgentID())
			}
		}
	})

	t.Run("SPEC-Integrations-001-AC-39 OwnNotifications only reads", func(t *testing.T) {
		home := t.TempDir()
		put(t, home, map[string][]byte{
			".codex/config.toml":        []byte("[tui]\nnotifications = true\n"),
			".gemini/settings.json":     []byte("{\"general\": {\"enableNotifications\": true}}\n"),
			".qwen/settings.json":       []byte("{\"general\": {\"terminalBell\": true}}\n"),
			".vibe/config.toml":         []byte("enable_notifications = true\n"),
			".config/amp/settings.json": []byte("{\"amp.notifications.enabled\": true}\n"),
		})
		before := tree(t, home)
		on := map[string]bool{}
		for _, in := range integrations.All() {
			on[in.AgentID()] = len(in.OwnNotifications(ctx, system(home, nil))) > 0
		}
		for _, id := range []string{"codex", "gemini-cli", "qwen-code", "vibe", "amp"} {
			if !on[id] {
				t.Errorf("%s: its own notifications aren't reported on", id)
			}
		}
		if after := tree(t, home); !mapsEqual(before, after) {
			t.Error("OwnNotifications changed a file")
		}
	})

	t.Run("SPEC-Integrations-001-AC-40 line Hooks match INV-02; argv Hooks hold HookCommand.Argv", func(t *testing.T) {
		_, changes := installed(t)
		inv02 := regexp.MustCompile(`^agentbell notify --agent [a-z0-9-]+( --event (done|waiting|error|running))?$`)
		for _, in := range integrations.All() {
			id := in.AgentID()
			if in.Unsupported() != "" {
				continue
			}
			var text []byte
			for _, c := range changes[id] {
				text = append(text, c.After...)
			}
			switch {
			case slices.Contains(argvForm, id):
				argvs := 0
				walk(t, jsonValue(t, text), func(obj map[string]any, _ string, _ map[string]any) {
					args, ok := obj["args"].([]any)
					if !ok {
						return
					}
					argvs++
					program := obj["command"]
					if program == nil {
						program = obj["exec"]
					}
					argv := []string{program.(string)}
					for _, a := range args {
						argv = append(argv, a.(string))
					}
					cmd := setup.HookCommand{Exe: goldenExe}
					if !slices.ContainsFunc([]alert.Event{alert.EventDone, alert.EventWaiting, alert.EventError, alert.EventRunning, ""}, func(e alert.Event) bool { return slices.Equal(argv, cmd.Argv(id, e)) }) {
						t.Errorf("%s: a Hook runs %q; want HookCommand.Argv", id, argv)
					}
				})
				if argvs == 0 {
					t.Errorf("%s: no argv Hook", id)
				}
			case slices.Contains(plugins, id):
				if !bytes.Contains(text, []byte(`spawn(exe, ["notify", "--agent", "`+id+`", "--event", event, arg], { detached: true, stdio: "ignore" })`)) {
					t.Errorf("%s: the plugin doesn't spawn AgentBell's argv detached", id)
				}
			default:
				// Each whole command AgentBell wrote: INV-02, and the Line of one of its Events.
				for _, l := range hookLines(t, id, changes[id]) {
					isLine := slices.ContainsFunc([]alert.Event{alert.EventDone, alert.EventWaiting, alert.EventError, alert.EventRunning, ""}, func(e alert.Event) bool {
						return l == setup.HookCommand{Exe: goldenExe}.Line(id, e)
					})
					if !inv02.MatchString(l) || !isLine {
						t.Errorf("%s: the Hook %q doesn't match INV-02, or isn't HookCommand.Line", id, l)
					}
				}
			}
		}
	})

	t.Run("SPEC-Integrations-001-AC-59 a line Hook by path is written whole in every file format", func(t *testing.T) {
		ctx := context.Background()
		for _, exe := range []string{"/home/u/.local/bin/agentbell", goldenExe} {
			cmd := setup.HookCommand{Exe: exe, ByPath: true}
			home, changes := installedWith(t, "linux", cmd)
			for _, in := range integrations.All() {
				id := in.AgentID()
				if in.Unsupported() != "" || slices.Contains(argvForm, id) || slices.Contains(plugins, id) {
					continue
				}
				for _, l := range hookLines(t, id, changes[id]) {
					isLine := slices.ContainsFunc([]alert.Event{alert.EventDone, alert.EventWaiting, alert.EventError, alert.EventRunning, ""}, func(e alert.Event) bool {
						return l == cmd.Line(id, e)
					})
					quoted := strings.HasPrefix(l, "'"+exe+"' notify ")
					plain := strings.HasPrefix(l, exe+" notify ")
					if !isLine || !edit.IsHookLine(l, id) || quoted == plain || quoted != strings.Contains(exe, " ") {
						t.Errorf("%s: the Hook %q; want HookCommand.Line naming %s", id, l, exe)
					}
				}
				applied(t, changes[id])
				sys := system(home, nil)
				sys.GOOS = "linux"
				if st := in.Check(ctx, sys, cmd); st.State != setup.HookInstalled && st.State != setup.HookNeedsTrust {
					t.Errorf("%s: Check says %s after Install with %s; want installed: %v", id, st.State, exe, st.Notes)
				}
			}
		}
	})

	t.Run("SPEC-Integrations-001-AC-41 no entry has a field the Agent's format doesn't define", func(t *testing.T) {
		_, changes := installed(t)
		// The keys of §3.1: of a hook (the object that runs AgentBell), and of what holds it (a
		// group's "hooks" list, Kiro's "action").
		fields := map[string]struct{ hook, holder []string }{
			"claude-code":     {[]string{"type", "command", "args", "async", "timeout"}, []string{"matcher", "hooks"}},
			"codex":           {[]string{"type", "command", "async"}, []string{"hooks"}},
			"gemini-cli":      {[]string{"type", "command", "timeout"}, []string{"matcher", "hooks"}},
			"antigravity-cli": {[]string{"type", "command", "timeout"}, nil},
			"copilot-cli":     {[]string{"type", "matcher", "exec", "args"}, nil},
			"grok-build":      {[]string{"type", "command"}, []string{"matcher", "hooks"}},
			"qwen-code":       {[]string{"type", "command", "timeout"}, []string{"matcher", "hooks"}},
			"kimi-code":       {[]string{"event", "command", "timeout"}, nil},
			"auggie":          {[]string{"type", "command", "args", "timeout"}, []string{"hooks"}},
			"devin":           {[]string{"type", "command", "timeout"}, []string{"hooks"}},
			"kiro":            {[]string{"type", "command"}, []string{"name", "trigger", "action", "timeout"}},
			"vibe":            {[]string{"name", "type", "match", "command", "timeout"}, nil},
			"aider":           {[]string{"notifications", "notifications-command"}, nil},
		}
		for id, want := range fields {
			checked := 0
			for _, c := range changes[id] {
				check := func(obj map[string]any, holderKey string, holder map[string]any) {
					if !strings.Contains(stringOf(obj["command"])+stringOf(obj["exec"])+stringOf(obj["notifications-command"]), "agentbell") {
						return
					}
					checked++
					for key := range obj {
						if !slices.Contains(want.hook, key) {
							t.Errorf("%s: %s: a hook has the field %q", id, c.Path, key)
						}
					}
					if holder != nil && want.holder != nil && (holderKey == "hooks" || holderKey == "action") {
						for key := range holder {
							if !slices.Contains(want.holder, key) {
								t.Errorf("%s: %s: an entry has the field %q", id, c.Path, key)
							}
						}
					}
				}
				entries(t, c, check)
			}
			if checked == 0 {
				t.Errorf("%s: no entry of AgentBell's was checked", id)
			}
		}
	})

	t.Run("SPEC-Integrations-001-AC-42 the *_HOME and *_DIR variables move each Agent's files", func(t *testing.T) {
		for _, tc := range []struct {
			variable, id string
			goos         string // "" for this machine's
			folder       string // the Agent's folder in the variable's; "" for the variable's own
		}{
			{"CLAUDE_CONFIG_DIR", "claude-code", "", ""},
			{"CODEX_HOME", "codex", "", ""},
			{"GEMINI_CLI_HOME", "gemini-cli", "", ".gemini"},
			{"QWEN_HOME", "qwen-code", "", ""},
			{"KIMI_CODE_HOME", "kimi-code", "", ""},
			{"COPILOT_HOME", "copilot-cli", "", ""},
			{"GROK_HOME", "grok-build", "", ""},
			{"VIBE_HOME", "vibe", "", ""},
			{"OPENCODE_CONFIG_DIR", "opencode", "", ""},
			{"XDG_CONFIG_HOME", "opencode", "", "opencode"},
			{"XDG_CONFIG_HOME", "amp", "", "amp"},
			{"APPDATA", "devin", "windows", "devin"},
			{"APPDATA", "zed", "windows", "Zed"},
		} {
			name := tc.id + " with " + tc.variable
			home, dir := t.TempDir(), t.TempDir()
			if tc.folder != "" {
				if err := os.Mkdir(filepath.Join(dir, tc.folder), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			sys := system(home, map[string]string{tc.variable: dir})
			if tc.goos != "" {
				sys.GOOS = tc.goos
			}
			in := integration(t, tc.id)
			if found := in.Detect(ctx, sys); !found.Installed {
				t.Errorf("%s: not detected (%+v)", name, found)
			}
			if in.Unsupported() != "" {
				continue // nothing to write
			}
			changes, err := in.Install(ctx, sys, setup.HookCommand{Exe: goldenExe})
			if err != nil || len(changes) == 0 {
				t.Errorf("%s: Install: %v, %d changes", name, err, len(changes))
			}
			for _, c := range changes {
				if !strings.HasPrefix(c.Path, dir+string(filepath.Separator)) {
					t.Errorf("%s: a change of %s, outside %s", name, c.Path, dir)
				}
			}
		}
	})
}

// jsonValue reads JSON or JSONC.
func jsonValue(t *testing.T, b []byte) any {
	t.Helper()
	std, err := hujson.Standardize(bytes.Clone(b))
	if err != nil {
		t.Fatalf("not JSON: %v\n%s", err, b)
	}
	var v any
	if err := json.Unmarshal(std, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// entries walks the file a change writes, read as its format: TOML, the YAML of AgentBell's block,
// or JSON; nothing for a script.
func entries(t *testing.T, c edit.Change, visit func(obj map[string]any, holderKey string, holder map[string]any)) {
	t.Helper()
	switch c.Format {
	case edit.FormatTOML:
		var v map[string]any
		if err := toml.Unmarshal(c.After, &v); err != nil {
			t.Fatalf("%s: %v", c.Path, err)
		}
		walk(t, v, visit)
	case edit.FormatYAML:
		var v map[string]any
		body, _ := edit.HasBlock(c.After)
		if err := yaml.Unmarshal([]byte(body), &v); err != nil {
			t.Fatalf("%s: %v", c.Path, err)
		}
		walk(t, v, visit)
	case edit.FormatJSON, edit.FormatJSONC, edit.FormatOwn:
		walk(t, jsonValue(t, c.After), visit)
	}
}

// walk calls visit for every object in v, with the key its holder has it under and that holder.
func walk(t *testing.T, v any, visit func(obj map[string]any, holderKey string, holder map[string]any)) {
	t.Helper()
	var at func(v any, key string, holder map[string]any)
	at = func(v any, key string, holder map[string]any) {
		switch v := v.(type) {
		case map[string]any:
			visit(v, key, holder)
			for k, child := range v {
				at(child, k, v)
			}
		case []any:
			for _, child := range v {
				at(child, key, holder)
			}
		}
	}
	at(v, "", nil)
}

// hookLines are the whole commands AgentBell wrote for the line-form Integration id: each
// command of its files, read as their format, and Cline's within its script line (D9).
func hookLines(t *testing.T, id string, changes []edit.Change) []string {
	t.Helper()
	var lines []string
	for _, c := range changes {
		if c.Format == edit.FormatScript {
			body, _ := edit.HasBlock(c.After)
			lines = append(lines, strings.TrimSuffix(body, "\n"))
			continue
		}
		entries(t, c, func(obj map[string]any, _ string, _ map[string]any) {
			for _, key := range []string{"command", "notifications-command"} {
				if s := stringOf(obj[key]); strings.Contains(s, "agentbell") {
					lines = append(lines, s)
				}
			}
		})
	}
	if len(lines) == 0 {
		t.Errorf("%s: no line Hook", id)
	}
	if id != "cline" {
		return lines
	}
	for i, l := range lines {
		// A script's line: the Line, reading no stdin and never stopping the script.
		unix, isUnix := strings.CutSuffix(l, " </dev/null || true")
		ps, isPS := strings.CutSuffix(l, " } catch { }")
		ps, isTry := strings.CutPrefix(ps, "try { $null | ")
		switch {
		case isUnix:
			lines[i] = unix
		case isPS && isTry:
			lines[i] = ps
		default:
			t.Errorf("%s: the script line %q", id, l)
		}
	}
	return lines
}

func stringOf(v any) string { s, _ := v.(string); return s }

// tree is every file below dir, by path.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		files[path] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

func TestFolder(t *testing.T) {
	t.Run("SPEC-Integrations-001-AC-49 each Integration's Map finds the working folder: the payload, then its own variables", func(t *testing.T) {
		mappers := map[string]alert.EventMapper{}
		for _, in := range integrations.All() {
			if m, ok := in.(alert.EventMapper); ok && in.Tier() != setup.TierUnsupported {
				mappers[m.AgentID()] = m
			}
		}
		// The payload sample holding the documented folder field, its Event, the Folder, and the
		// Integration's own variables in the order of *Folder sources*.
		cases := []struct {
			id, sample string
			event      alert.Event
			folder     string
			vars       []string
		}{
			{"claude-code", "claude-code/payloads/stop.json", alert.EventDone, "/home/dev/app", []string{"CLAUDE_PROJECT_DIR"}},
			{"codex", "codex/payloads/permission-request.json", alert.EventWaiting, "/work", nil},
			{"gemini-cli", "gemini-cli/payloads/after-agent.json", alert.EventDone, "/work/app", []string{"GEMINI_PROJECT_DIR"}},
			{"antigravity-cli", "antigravity-cli/payloads/stop-done.json", "", "/workspace/project", nil},
			{"copilot-cli", "copilot-cli/payloads/agent-stop.json", alert.EventDone, "/work", nil},
			{"opencode", "", alert.EventDone, "/w/o", nil},
			{"grok-build", "grok-build/payloads/stop.json", alert.EventDone, "/p", []string{"GROK_WORKSPACE_ROOT", "CURSOR_PROJECT_DIR"}},
			{"grok-build", "grok-build/payloads/desktop-completed.json", "", "/Users/u/grok", []string{"GROK_WORKSPACE_ROOT", "CURSOR_PROJECT_DIR"}},
			{"qwen-code", "qwen-code/payloads/stop.json", alert.EventDone, "/work/app", []string{"QWEN_PROJECT_DIR"}},
			{"kimi-code", "kimi-code/payloads/stop.json", alert.EventDone, "/p", nil},
			{"auggie", "auggie/payloads/stop-end-turn.json", "", "/Users/u/project", []string{"AUGMENT_PROJECT_DIR"}},
			{"devin", "", alert.EventDone, "", []string{"DEVIN_PROJECT_DIR"}},
			{"kiro", "kiro/payloads/stop.json", alert.EventDone, "/p", nil},
			{"vibe", "vibe/payloads/turn_completed.json", "", "/p", nil},
			{"aider", "", alert.EventWaiting, "", nil},
			{"cline", "", alert.EventDone, "", nil},
			{"amp", "", alert.EventDone, "/w/a", nil},
		}
		plugin := map[string][]byte{
			"opencode": []byte(`{"session":"s-1","message":"","cwd":"/w/o"}`),
			"amp":      []byte(`{"session":"","message":"","cwd":"/w/a"}`),
		}
		folderKeys := regexp.MustCompile(`"(cwd|workspaceRoot|workspace_roots|workspacePaths)"`)
		seen := map[string]bool{}
		for _, c := range cases {
			m, ok := mappers[c.id]
			if !ok {
				t.Fatalf("%s: no EventMapper in All()", c.id)
			}
			seen[c.id] = true
			payload := plugin[c.id]
			if c.sample != "" {
				payload = testdata(t, c.sample)
			}
			none := func(string) string { return "" }
			got, ok := m.Map(alert.HookInput{Event: c.event, Payload: payload, Getenv: none})
			if !ok || got.Folder != c.folder {
				t.Errorf("%s %s: Map Folder %q ok=%v; want %q", c.id, c.sample, got.Folder, ok, c.folder)
			}
			// Event, Session and Message don't depend on the folder: the payload without its folder
			// fields maps to the same.
			bare := folderKeys.ReplaceAll(payload, []byte(`"ignored-by-0.5"`))
			old, _ := m.Map(alert.HookInput{Event: c.event, Payload: bare, Getenv: none})
			got.Folder = ""
			if got != old {
				t.Errorf("%s %s: Map %+v; want %+v as without the folder", c.id, c.sample, got, old)
			}
			// Without a payload: the first of its own variables that is set, else "".
			for i, name := range c.vars {
				env := map[string]string{}
				for _, later := range c.vars[i:] {
					env[later] = "/env/" + later
				}
				got, _ := m.Map(alert.HookInput{Event: alert.EventDone, Getenv: func(k string) string { return env[k] }})
				if want := "/env/" + name; got.Folder != want {
					t.Errorf("%s with %v and no payload: Folder %q; want %q", c.id, env, got.Folder, want)
				}
			}
			all := func(k string) string { return "/env/" + k }
			if len(c.vars) == 0 {
				if got, _ := m.Map(alert.HookInput{Event: alert.EventDone, Getenv: all}); got.Folder != "" {
					t.Errorf("%s has no variables of its own, yet Folder is %q", c.id, got.Folder)
				}
			} else if c.sample != "" {
				// The payload comes first.
				if got, _ := m.Map(alert.HookInput{Event: c.event, Payload: payload, Getenv: all}); got.Folder != c.folder {
					t.Errorf("%s: Folder %q with its variables set; want the payload's %q", c.id, got.Folder, c.folder)
				}
			}
		}
		for id := range mappers {
			if !seen[id] {
				t.Errorf("%s has no AC-49 case", id)
			}
		}
	})
}

// startEvents are each Integration's two start hook events (SPEC-Integrations-001 §3.1 *Start
// hooks*), as its files or plugin name them.
var startEvents = map[string][2]string{
	"claude-code":     {"UserPromptSubmit", "PreToolUse"},
	"codex":           {"UserPromptSubmit", "PreToolUse"},
	"gemini-cli":      {"BeforeAgent", "BeforeTool"},
	"antigravity-cli": {"PreInvocation", "PreToolUse"},
	"copilot-cli":     {"userPromptSubmitted", "preToolUse"},
	"opencode":        {"session.status", "tool.execute.before"},
	"grok-build":      {"UserPromptSubmit", "PreToolUse"},
	"qwen-code":       {"UserPromptSubmit", "PreToolUse"},
	"kimi-code":       {"UserPromptSubmit", "PreToolUse"},
	"auggie":          {"PromptSubmit", "PreToolUse"},
	"devin":           {"UserPromptSubmit", "PreToolUse"},
	"kiro":            {"UserPromptSubmit", "PreToolUse"},
	"vibe":            {"pre_agent", "pre_tool"},
	"amp":             {"agent.start", "tool.call"},
}

// noStart are the Integrations that can't report running (D19).
var noStart = []string{"aider", "cline"}

// runningHook finds a start hook's command in a file: the line's Event, or the argv's.
var runningHook = regexp.MustCompile(`--event running\b|"running"`)

// startOf is the Integrations with start hooks, with what setup writes for each in an empty HOME.
func startOf(t *testing.T) (home string, changes map[string][]edit.Change) {
	t.Helper()
	home, changes = installed(t)
	for id := range changes {
		if _, ok := startEvents[id]; !ok && !slices.Contains(noStart, id) {
			t.Errorf("%s is neither in startEvents nor in noStart", id)
		}
	}
	return home, changes
}

func TestStartHooks(t *testing.T) {
	ctx := context.Background()
	cmd := setup.HookCommand{Exe: goldenExe}

	t.Run("SPEC-Integrations-001-AC-51 every Integration with start hooks writes its two entries, and only those", func(t *testing.T) {
		home, changes := startOf(t)
		for id, names := range startEvents {
			var text []byte
			for _, c := range changes[id] {
				text = append(text, c.After...)
			}
			for _, name := range names {
				if !bytes.Contains(text, []byte(name)) {
					t.Errorf("%s: no %s entry", id, name)
				}
			}
			if slices.Contains(plugins, id) {
				continue // the plugin's own test runs its handlers (AC-57)
			}
			want := 2
			if id == "grok-build" {
				want = 4 // two in the TUI's file, two in the desktop app's (D21)
			}
			if n := len(runningHook.FindAll(text, -1)); n != want {
				t.Errorf("%s: %d start hooks; want %d", id, n, want)
			}
			applied(t, changes[id])
			st := integration(t, id).Check(ctx, system(home, nil), cmd)
			if _, ok := st.Events[alert.EventRunning]; !ok {
				t.Errorf("%s: Check has no running in Events: %v", id, st.Events)
			}
		}
		// The golden files of the Integrations that can't report running hold no start hook.
		for _, name := range []string{"aider/after-user-conf.yml", "cline/TaskComplete", "cline/TaskComplete.ps1"} {
			if runningHook.Match(testdata(t, name)) {
				t.Errorf("%s holds a start hook", name)
			}
		}
	})

	t.Run("SPEC-Integrations-001-AC-52 a start hook maps to running with no message; no other Hook does", func(t *testing.T) {
		none := func(string) string { return "" }
		shared := []byte(`{"session_id":"s-52","cwd":"/p52","message":"m","notification_type":"permission_prompt"}`)
		plugin := []byte(`{"session":"s-52","message":"m","cwd":"/p52"}`)
		for _, in := range integrations.All() {
			id := in.AgentID()
			m, ok := in.(alert.EventMapper)
			if !ok || in.Unsupported() != "" {
				continue
			}
			sample := shared
			if slices.Contains(plugins, id) {
				sample = plugin
			}
			_, starts := startEvents[id]
			for _, payload := range [][]byte{nil, []byte("{not json"), sample} {
				if starts {
					got, ok := m.Map(alert.HookInput{Event: alert.EventRunning, Payload: payload, Getenv: none})
					if !ok || got.Event != alert.EventRunning || got.Message != "" {
						t.Errorf("%s: a start hook with %q maps to %+v, %v; want running, no message", id, payload, got, ok)
					}
					if bytes.Equal(payload, sample) && (got.Session != "s-52" || got.Folder != "/p52") {
						t.Errorf("%s: a start hook with %s maps to Session %q, Folder %q; want s-52, /p52", id, payload, got.Session, got.Folder)
					}
				}
				for _, e := range []alert.Event{alert.EventDone, alert.EventWaiting, alert.EventError, ""} {
					if got, ok := m.Map(alert.HookInput{Event: e, Payload: payload, Getenv: none}); ok && got.Event == alert.EventRunning {
						t.Errorf("%s: its %q Hook with %q maps to running", id, e, payload)
					}
				}
			}
		}
	})

	t.Run("SPEC-Integrations-001-AC-53 each Agent's own start payloads map to running, with its Session and folder", func(t *testing.T) {
		for _, c := range []struct {
			id, sample      string
			env             map[string]string
			session, folder string
		}{
			{"claude-code", "claude-code/payloads/user-prompt-submit.json", nil, "0b7c1a52-5e0f-4b8e-9a51-3f6f6f1d2c11", "/home/dev/app"},
			{"claude-code", "claude-code/payloads/pre-tool-use.json", nil, "0b7c1a52-5e0f-4b8e-9a51-3f6f6f1d2c11", "/home/dev/app"},
			// A Codex subagent's hook carries its parent's session_id: it counts for the parent.
			{"codex", "codex/payloads/pre-tool-use-subagent.json", nil, "cx-1", "/work"},
			{"auggie", "auggie/payloads/pre-tool-use.json", nil, "conv-xyz789", "/Users/u/project"},
			{"devin", "devin/payloads/pre-tool-use.json", map[string]string{"DEVIN_PROJECT_DIR": "/d/proj"}, "dv-1", "/d/proj"},
			{"kiro", "kiro/payloads/user-prompt-submit.json", nil, "abc123-def456-789", "/p"},
			{"vibe", "vibe/payloads/pre-tool.json", nil, "vb-1", "/p"},
			{"grok-build", "grok-build/payloads/pre-tool-use.json", nil, "gk-1", "/p"},
		} {
			m := integration(t, c.id).(alert.EventMapper)
			got, ok := m.Map(alert.HookInput{Event: alert.EventRunning, Payload: testdata(t, c.sample), Getenv: func(k string) string { return c.env[k] }})
			if want := (alert.Mapped{Event: alert.EventRunning, Session: c.session, Folder: c.folder}); !ok || got != want {
				t.Errorf("%s: Map is %+v, %v; want %+v", c.sample, got, ok, want)
			}
		}
		// Grok Build drops a subagent's done, not its start hooks (D18).
		sub := []byte(`{"hookEventName":"PreToolUse","sessionId":"gk-1","cwd":"/p","subagentType":"explore"}`)
		if got, ok := integration(t, "grok-build").(alert.EventMapper).Map(alert.HookInput{Event: alert.EventRunning, Payload: sub, Getenv: func(string) string { return "" }}); !ok || got.Event != alert.EventRunning {
			t.Errorf("Grok Build: a subagent's start hook maps to %+v, %v; want running", got, ok)
		}
	})

	t.Run("SPEC-Integrations-001-AC-55 files of AgentBell 0.6.2 are partial or outdated, and setup adds the start entries", func(t *testing.T) {
		// Where each file of testdata/v0.6.2 goes: what AgentBell 0.6.2 wrote in an empty HOME.
		old := map[string]string{
			"aider.yml":               ".aider.conf.yml",
			"amp.js":                  ".config/amp/plugins/agentbell.js",
			"antigravity-cli.json":    ".gemini/config/hooks.json",
			"auggie.json":             ".augment/settings.json",
			"claude-code.json":        ".claude/settings.json",
			"cline-TaskComplete":      "Documents/Cline/Hooks/TaskComplete",
			"cline-TaskError":         "Documents/Cline/Hooks/TaskError",
			"codex.json":              ".codex/hooks.json",
			"copilot-cli.json":        ".copilot/hooks/agentbell.json",
			"devin.json":              ".config/devin/config.json",
			"gemini-cli.json":         ".gemini/settings.json",
			"grok-build-desktop.json": ".cursor/hooks.json",
			"grok-build.json":         ".grok/hooks/agentbell.json",
			"kimi-code.toml":          ".kimi-code/config.toml",
			"kiro.json":               ".kiro/hooks/agentbell.json",
			"opencode.js":             ".config/opencode/plugins/agentbell.js",
			"qwen-code.json":          ".qwen/settings.json",
			"vibe.toml":               ".vibe/hooks.toml",
		}
		// The program the files run is there: they are AgentBell's of another version, not stale.
		exe := filepath.Join(t.TempDir(), "agentbell")
		if err := os.WriteFile(exe, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := setup.HookCommand{Exe: exe}
		oldExe, _ := json.Marshal(goldenExe)
		newExe, _ := json.Marshal(exe)
		markers := map[string][]byte{".grok/config.toml": []byte("# no settings\n"), ".cursor/argv.json": []byte("{}\n")}
		// What setup writes in an empty HOME: the files 0.6.2's become.
		fresh := t.TempDir()
		put(t, fresh, markers)
		want := map[string][]edit.Change{}
		for _, in := range integrations.All() {
			if in.Unsupported() == "" {
				want[in.AgentID()], _ = in.Install(ctx, system(fresh, nil), cmd)
			}
		}
		home := t.TempDir()
		files := maps.Clone(markers)
		for name, path := range old {
			b := bytes.ReplaceAll(testdata(t, "v0.6.2/"+name), oldExe, newExe)
			// The plugins write it in ASCII, with \u escapes.
			files[path] = bytes.ReplaceAll(b, []byte(`"/opt/agent bell \u00e9/agentbell"`), newExe)
		}
		put(t, home, files)
		sys := system(home, nil)
		// The files AgentBell owns whole (its own files, its blocks, the plugins) are outdated; in
		// the others, running alone is absent.
		whole := []string{"copilot-cli", "opencode", "grok-build", "kimi-code", "kiro", "vibe", "amp"}
		for _, in := range integrations.All() {
			id := in.AgentID()
			if in.Unsupported() != "" {
				continue
			}
			before := in.Check(ctx, sys, cmd)
			_, starts := startEvents[id]
			wantState := setup.HookPartial
			switch {
			case !starts:
				wantState = setup.HookInstalled
			case slices.Contains(whole, id):
				wantState = setup.HookOutdated
			default:
				if before.Events[alert.EventRunning] != setup.HookAbsent {
					t.Errorf("%s: running is %q in 0.6.2's files; want absent", id, before.Events[alert.EventRunning])
				}
			}
			if before.State != wantState {
				t.Errorf("%s: Check of 0.6.2's files is %q (%v); want %q", id, before.State, before.Events, wantState)
			}
			changes, err := in.Install(ctx, sys, cmd)
			if err != nil {
				t.Fatalf("%s: Install: %v", id, err)
			}
			if !starts {
				if len(changes) != 0 {
					t.Errorf("%s: Install over 0.6.2's files: %d changes; want none", id, len(changes))
				}
				continue
			}
			if len(changes) == 0 {
				t.Errorf("%s: Install over 0.6.2's files changes nothing", id)
			}
			// 0.6.2's files hold AgentBell's entries only: with the start entries added, each is
			// what setup writes in an empty HOME.
			for _, c := range changes {
				rel, _ := filepath.Rel(home, c.Path)
				found := false
				for _, w := range want[id] {
					if wrel, _ := filepath.Rel(fresh, w.Path); wrel == rel {
						found = true
						if !bytes.Equal(c.After, w.After) {
							t.Errorf("%s: %s after setup:\n%s\nwant\n%s", id, rel, c.After, w.After)
						}
					}
				}
				if !found {
					t.Errorf("%s: a change of %s, which setup doesn't write in an empty HOME", id, rel)
				}
			}
			applied(t, changes)
			after := in.Check(ctx, sys, cmd)
			wantAfter := setup.HookInstalled
			if id == "codex" {
				wantAfter = setup.HookNeedsTrust // until the new entries are trusted in Codex
			}
			if after.State != wantAfter {
				t.Errorf("%s: Check after setup is %q; want %q", id, after.State, wantAfter)
			}
		}
	})

	t.Run("SPEC-Integrations-001-AC-56 Aider and Cline get no start hook, and status doesn't miss one", func(t *testing.T) {
		home, changes := startOf(t)
		for _, id := range noStart {
			for _, c := range changes[id] {
				if runningHook.Match(c.After) {
					t.Errorf("%s: %s holds a start hook", id, c.Path)
				}
			}
			applied(t, changes[id])
			st := integration(t, id).Check(ctx, system(home, nil), cmd)
			if _, ok := st.Events[alert.EventRunning]; ok || st.State != setup.HookInstalled {
				t.Errorf("%s: Check is %q with Events %v; want installed, no running", id, st.State, st.Events)
			}
		}
	})
}

// SPDX-License-Identifier: MIT

package integrations_test

import (
	"bytes"
	"context"
	"encoding/json"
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
	{"codex", "Codex CLI", setup.TierMust},
	{"gemini-cli", "Gemini CLI", setup.TierMust},
	{"antigravity-cli", "Antigravity CLI", setup.TierMust},
	{"copilot-cli", "GitHub Copilot CLI", setup.TierMust},
	{"opencode", "OpenCode", setup.TierMust},
	{"grok-build", "Grok Build", setup.TierMust},
	{"qwen-code", "Qwen Code", setup.TierShould},
	{"kimi-code", "Kimi Code CLI", setup.TierShould},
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
	home = t.TempDir()
	put(t, home, map[string][]byte{".grok/config.toml": []byte("# no settings\n"), ".cursor/argv.json": []byte("{}\n")})
	changes = map[string][]edit.Change{}
	for _, in := range integrations.All() {
		if in.Unsupported() != "" {
			continue
		}
		c, err := in.Install(context.Background(), system(home, nil), setup.HookCommand{Exe: goldenExe})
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
		inv02 := regexp.MustCompile(`^agentbell notify --agent [a-z0-9-]+( --event (done|waiting|error))?$`)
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
					if !slices.ContainsFunc([]alert.Event{alert.EventDone, alert.EventWaiting, alert.EventError, ""}, func(e alert.Event) bool { return slices.Equal(argv, cmd.Argv(id, e)) }) {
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
				var lines []string
				for _, c := range changes[id] {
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
				for _, l := range lines {
					if id == "cline" {
						// A script's line: the Line, reading no stdin and never stopping the script.
						unix, isUnix := strings.CutSuffix(l, " </dev/null || true")
						ps, isPS := strings.CutSuffix(l, " } catch { }")
						ps, isTry := strings.CutPrefix(ps, "try { $null | ")
						switch {
						case isUnix:
							l = unix
						case isPS && isTry:
							l = ps
						default:
							t.Errorf("%s: the script line %q", id, l)
						}
					}
					isLine := slices.ContainsFunc([]alert.Event{alert.EventDone, alert.EventWaiting, alert.EventError, ""}, func(e alert.Event) bool {
						return l == setup.HookCommand{Exe: goldenExe}.Line(id, e)
					})
					if !inv02.MatchString(l) || !isLine {
						t.Errorf("%s: the Hook %q doesn't match INV-02, or isn't HookCommand.Line", id, l)
					}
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

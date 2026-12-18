// SPDX-License-Identifier: MIT

package integrations

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
)

// codex is Codex CLI. Checked against Codex CLI 0.175.0, its hooks documentation and its source on
// 2026-12-09: user hooks live in $CODEX_HOME/hooks.json or under [hooks] in config.toml, and Codex
// loads and runs both when both have some; a command hook runs through the user's shell (cmd.exe
// on Windows); "async" hooks run in the background and their output is not read; a hook runs only
// once the user trusts it (/hooks), which Codex records in config.toml under
// [hooks.state."<file>:<event>:<group>:<handler>"] as trusted_hash; there is no event for an error.
type codex struct{}

const codexID = "codex"

func (codex) AgentID() string     { return codexID }
func (codex) AgentName() string   { return "Codex CLI" }
func (codex) Tier() setup.Tier    { return setup.TierMust }
func (codex) Unsupported() string { return "" }

// Host is never true: Codex sets nothing in a Hook's environment that only it would.
func (codex) Host(func(string) string) (isHost bool, session string) { return false, "" }

func (codex) Overlaps(context.Context, setup.System) []string { return nil }

func (codex) Map(in alert.HookInput) (alert.Mapped, bool) { return sharedMap(in), true }

// dir is Codex's home folder.
func (codex) dir(sys setup.System) string {
	if dir := sys.Getenv("CODEX_HOME"); dir != "" {
		return dir
	}
	return filepath.Join(sys.Home, ".codex")
}

func (c codex) jsonFile(sys setup.System) string { return filepath.Join(c.dir(sys), "hooks.json") }
func (c codex) tomlFile(sys setup.System) string { return filepath.Join(c.dir(sys), "config.toml") }

func (c codex) Detect(ctx context.Context, sys setup.System) setup.Detection {
	if _, err := sys.LookPath("codex"); err == nil {
		return setup.Detection{Installed: true, Evidence: "codex on PATH", Version: sys.Version(ctx, []string{"codex", "--version"})}
	}
	if info, err := sys.Stat(c.dir(sys)); err == nil && info.IsDir() {
		return setup.Detection{Installed: true, Evidence: c.dir(sys) + " exists"}
	}
	return setup.Detection{}
}

// codexGroups are the lists of hooks.json that the Hooks go into. The command is the line form:
// it never changes across versions of AgentBell, so the user's trust survives an upgrade (EC-04).
var codexGroups = hookGroups{
	id: codexID,
	lists: []hookList{
		{alert.EventDone, "Stop", "", false},
		{alert.EventWaiting, "PermissionRequest", "", false},
		// The start hooks (SPEC-Integrations-001 D16): the prompt, and every tool call, no matcher.
		{alert.EventRunning, "UserPromptSubmit", "", false},
		{alert.EventRunning, "PreToolUse", "", false},
	},
	entry: func(cmd setup.HookCommand, l hookList) []byte {
		return compact(hookGroup{Hooks: []groupHook{{Type: "command", Command: cmd.Line(codexID, l.event), Async: true}}})
	},
}

// codexLabels are Codex's names of the hook events in the keys of its trust records.
var codexLabels = map[string]string{
	"Stop": "stop", "PermissionRequest": "permission_request",
	"UserPromptSubmit": "user_prompt_submit", "PreToolUse": "pre_tool_use",
}

// block is AgentBell's block for config.toml: one group per Event.
func (codex) block(cmd setup.HookCommand) string {
	var b strings.Builder
	for i, l := range codexGroups.lists {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "[[hooks.%s]]\n[[hooks.%s.hooks]]\ntype = \"command\"\ncommand = %s\nasync = true\n",
			l.name, l.name, strconv.Quote(cmd.Line(codexID, l.event)))
	}
	return b.String()
}

// split parts the body of AgentBell's block into its own tables and those Codex added to it. Codex
// adds a trust record (a table under hooks.state) after the last table it sees, which can be
// inside the block when the block ends the file: that table is the user's and must outlive the
// block (Q6).
func (codex) split(body string) (ours, theirs string) {
	own := map[string]bool{}
	for _, l := range codexGroups.lists {
		own["[[hooks."+l.name+"]]"], own["[[hooks."+l.name+".hooks]]"] = true, true
	}
	var mine, others strings.Builder
	in := &mine // lines before any table are AgentBell's
	for line := range strings.Lines(body) {
		if header := strings.TrimSpace(line); strings.HasPrefix(header, "[") {
			in = &others
			if own[header] {
				in = &mine
			}
		}
		in.WriteString(line)
	}
	return mine.String(), strings.Trim(others.String(), "\n")
}

// sameBlock reports whether the tables of a block are those of want, whatever blank lines Codex
// left between them.
func sameBlock(ours, want string) bool {
	squeeze := func(s string) string {
		var b strings.Builder
		for line := range strings.Lines(s) {
			if strings.TrimSpace(line) != "" {
				b.WriteString(line)
			}
		}
		return b.String()
	}
	return squeeze(ours) == squeeze(want)
}

// config reads config.toml: its bytes (nil when there is none) and its tables. E_PARSE when it
// can't be read.
func (c codex) config(sys setup.System) (before []byte, cfg map[string]any, err error) {
	path := c.tomlFile(sys)
	if before, err = sys.File(path); err != nil || before == nil {
		return before, nil, err
	}
	if cfg, err = readTOML(before); err != nil {
		return nil, nil, edit.At(path, err)
	}
	return before, cfg, nil
}

// readTOML reads b as TOML: E_PARSE with the place it can't be read.
func readTOML(b []byte) (map[string]any, error) {
	var cfg map[string]any
	err := toml.Unmarshal(b, &cfg)
	var decode *toml.DecodeError
	if errors.As(err, &decode) {
		line, column := decode.Position()
		return nil, &edit.Error{Code: edit.CodeParse, Message: fmt.Sprintf("line %d, column %d", line, column)}
	}
	if err != nil {
		return nil, &edit.Error{Code: edit.CodeParse, Message: "it isn't TOML"}
	}
	return cfg, nil
}

// table is the table at key in t; nil when there is none.
func table(t map[string]any, key string) map[string]any {
	sub, _ := t[key].(map[string]any)
	return sub
}

// usesTOML reports whether the user's hooks are in config.toml: then AgentBell's go there too, and
// Codex never warns about two sources (D8). AgentBell's own block doesn't count, nor do Codex's
// trust records (hooks.state): any other key under hooks is a hook of the user's (Q3, Q6).
func usesTOML(before []byte) bool {
	if before == nil {
		return false
	}
	cfg, err := readTOML(edit.RemoveBlock(before))
	if err != nil {
		return false
	}
	for key := range table(cfg, "hooks") {
		if key != "state" {
			return true
		}
	}
	return false
}

func (c codex) Install(_ context.Context, sys setup.System, cmd setup.HookCommand) ([]edit.Change, error) {
	before, _, err := c.config(sys)
	if err != nil {
		return nil, err
	}
	var changes []edit.Change
	if !usesTOML(before) {
		change, err := codexGroups.install(sys, c.jsonFile(sys), cmd)
		if err != nil {
			return nil, err
		}
		changes = append(one(change), c.unblock(sys, before)...)
		return changes, nil
	}
	// The user's hooks are in config.toml: AgentBell's go there, and leave hooks.json.
	if gone, err := codexGroups.remove(sys, c.jsonFile(sys)); err != nil {
		return nil, err
	} else if gone != nil {
		changes = append(changes, *gone)
	}
	path, body := c.tomlFile(sys), c.block(cmd)
	now, has := edit.HasBlock(before)
	ours, theirs := c.split(now)
	if has && sameBlock(ours, body) {
		return changes, nil
	}
	// At the end: the user's groups keep their places in each list, and so the keys of their trust.
	after, err := edit.SetBlock(edit.AfterBlock(before, theirs), body, edit.BlockAtEnd, edit.CheckTOML)
	if err != nil {
		return nil, edit.At(path, err)
	}
	change := edit.Change{Path: path, Format: edit.FormatTOML, Before: before, After: after, Mode: 0o644}
	verb := "add"
	if _, has := edit.HasBlock(before); has {
		verb = "update"
	}
	for _, l := range codexGroups.lists {
		change.Summary = append(change.Summary, verb+" "+l.name+" hook: "+strings.Join(alert.NotifyArgs(codexID, l.event), " "))
	}
	return append(changes, change), nil
}

// unblock is the change that takes AgentBell's block out of config.toml, but not the tables Codex
// added to it; none when it has none.
func (c codex) unblock(sys setup.System, before []byte) []edit.Change {
	now, has := edit.HasBlock(before)
	if !has {
		return nil
	}
	_, theirs := c.split(now)
	after := edit.RemoveBlock(edit.AfterBlock(before, theirs))
	change := edit.Change{Path: c.tomlFile(sys), Format: edit.FormatTOML, Before: before, After: after, Mode: 0o644}
	for _, l := range codexGroups.lists {
		change.Summary = append(change.Summary, "remove "+l.name+" hook")
	}
	return []edit.Change{change}
}

// Remove takes the block out of config.toml without reading it as TOML: a config.toml that can't
// be read doesn't stop it (Q6).
func (c codex) Remove(_ context.Context, sys setup.System) ([]edit.Change, error) {
	before, err := sys.File(c.tomlFile(sys))
	if err != nil {
		return nil, err
	}
	change, err := codexGroups.remove(sys, c.jsonFile(sys))
	if err != nil {
		return nil, err
	}
	return append(one(change), c.unblock(sys, before)...), nil
}

const codexTrustNote = "Trust the hook once in Codex: run /hooks"

func (c codex) Check(_ context.Context, sys setup.System, cmd setup.HookCommand) setup.HookStatus {
	st := setup.HookStatus{Events: map[alert.Event]setup.HookState{}}
	blocked := func() setup.HookStatus {
		st.State, st.Problem = setup.HookBlocked, edit.CodeParse
		return st
	}
	before, cfg, err := c.config(sys)
	if err != nil {
		st.Files = []string{c.tomlFile(sys)}
		return blocked()
	}
	_, doc, _, err := codexGroups.open(sys, c.jsonFile(sys))
	if err != nil {
		st.Files = []string{c.jsonFile(sys)}
		return blocked()
	}
	inJSON := codexGroups.states(sys, doc, cmd)
	body, inTOML := edit.HasBlock(before)
	ours, _ := c.split(body)
	// where says, for each list, which group of which file is AgentBell's: the key of its trust.
	var where func(l hookList) (file string, group int)
	inBoth := false // AgentBell's entries are in hooks.json too: setup takes them out
	if usesTOML(before) {
		st.Files = []string{c.tomlFile(sys)}
		for _, l := range codexGroups.lists {
			inBoth = inBoth || inJSON[l.event] != setup.HookAbsent
			switch {
			case !inTOML && inJSON[l.event] == setup.HookAbsent:
				st.Events[l.event] = setup.HookAbsent
			case sameBlock(ours, c.block(cmd)) && inJSON[l.event] == setup.HookAbsent:
				st.Events[l.event] = setup.HookInstalled
			default:
				st.Events[l.event] = setup.HookOutdated // or in the other file: setup moves it
			}
		}
		where = func(l hookList) (string, int) { return c.tomlFile(sys), codexTOMLGroup(cfg, l.name) }
		if inBoth {
			st.Files = append(st.Files, c.jsonFile(sys))
		}
	} else {
		st.Files = []string{c.jsonFile(sys)}
		for _, l := range codexGroups.lists {
			st.Events[l.event] = inJSON[l.event]
			if inTOML {
				st.Events[l.event] = setup.HookOutdated // a block in config.toml: setup moves it here
			}
		}
		if inTOML {
			st.Files = append(st.Files, c.tomlFile(sys))
		}
		where = func(l hookList) (string, int) {
			_, first := codexGroups.ours(doc, "/hooks/"+l.name)
			return c.jsonFile(sys), first
		}
	}
	st.State = overall(st.Events)
	if st.State == setup.HookInstalled {
		for _, l := range codexGroups.lists {
			file, group := where(l)
			if !trusted(sys, cfg, file, codexLabels[l.name], group) {
				st.State, st.Notes = setup.HookNeedsTrust, []string{codexTrustNote}
				break
			}
		}
	}
	return st
}

// codexTOMLGroup is the place of AgentBell's group in the list of config.toml named event; -1
// when it has none.
func codexTOMLGroup(cfg map[string]any, event string) int {
	groups, _ := table(cfg, "hooks")[event].([]any)
	for i, g := range groups {
		group, _ := g.(map[string]any)
		hooks, _ := group["hooks"].([]any)
		ours := len(hooks) > 0
		for _, h := range hooks {
			hook, _ := h.(map[string]any)
			command, _ := hook["command"].(string)
			ours = ours && edit.IsHookLine(command, codexID)
		}
		if ours {
			return i
		}
	}
	return -1
}

// trusted reports whether Codex records the trust of the hook at group in the list label of file:
// a trusted_hash at its key (Q4). Codex's hash can't be checked here, so any hash counts.
func trusted(sys setup.System, cfg map[string]any, file, label string, group int) bool {
	if group < 0 {
		return false
	}
	suffix := ":" + label + ":" + strconv.Itoa(group) + ":0"
	for key, v := range table(table(cfg, "hooks"), "state") {
		state, _ := v.(map[string]any)
		hash, _ := state["trusted_hash"].(string)
		if hash != "" && strings.HasSuffix(key, suffix) && samePath(sys, strings.TrimSuffix(key, suffix), file) {
			return true
		}
	}
	return false
}

// samePath compares a path in a key of Codex's with a file's path: Codex may write it with
// Windows' \\?\ prefix, Windows paths are the same in any case, and a path through a link (a
// linked ~/.codex) is the same file (Q6).
func samePath(sys setup.System, key, file string) bool {
	key = strings.TrimPrefix(key, `\\?\`)
	if sys.GOOS == "windows" {
		clean := func(p string) string { return strings.TrimRight(strings.ReplaceAll(p, "/", `\`), `\`) }
		if strings.EqualFold(clean(key), clean(file)) {
			return true
		}
	} else if path.Clean(key) == path.Clean(file) || filepath.Clean(key) == filepath.Clean(file) {
		return true
	}
	one, err := sys.Stat(key)
	if err != nil {
		return false
	}
	other, err := sys.Stat(file)
	return err == nil && os.SameFile(one, other)
}

// OwnNotifications reads tui.notifications, which is on unless it is false or an empty list. Codex
// on PATH without its folder yet has them on: the default (Q6).
func (c codex) OwnNotifications(_ context.Context, sys setup.System) []string {
	info, err := sys.Stat(c.dir(sys))
	if _, onPath := sys.LookPath("codex"); (err != nil || !info.IsDir()) && onPath != nil {
		return nil // no Codex here
	}
	_, cfg, err := c.config(sys)
	if err != nil {
		return nil
	}
	on := true
	switch v := table(cfg, "tui")["notifications"].(type) {
	case bool:
		on = v
	case []any:
		on = len(v) > 0
	}
	if !on {
		return nil
	}
	return []string{"Codex tui.notifications"}
}

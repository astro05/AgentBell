// SPDX-License-Identifier: MIT

package setup_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/cli/ui"
	"github.com/astro05/AgentBell/internal/setup"
	"github.com/astro05/AgentBell/internal/setup/edit"
	"github.com/astro05/AgentBell/internal/setup/setuptest"
)

// The keys of a terminal in raw mode.
const (
	keyDown  = "\x1b[B"
	keyUp    = "\x1b[A"
	keyEsc   = "\x1b"
	keyCtrlC = "\x03"
	keyEnter = "\r"
)

// keys hands out one key for each Read, as a person types them, and then ends.
type keys []string

func (k *keys) Read(p []byte) (int, error) {
	if len(*k) == 0 {
		return 0, io.EOF
	}
	n := copy(p, (*k)[0])
	*k = (*k)[1:]
	return n, nil
}

func typed(ks ...string) *keys { k := keys(ks); return &k }

// The items of most tests: a detected Agent, one that has the Hook, and one that can't have one.
func abu() []setup.PickItem {
	return []setup.PickItem{
		{ID: "a", Name: "Agent A", About: "detected", Ticked: true},
		{ID: "b", Name: "Agent B", About: "hook installed", Ticked: true},
		{ID: "u", Name: "Agent U", Unsupported: "Agent U has no hooks."},
	}
}

// frames cuts what the raw-mode picker drew into its frames, each a list of lines as shown.
func frames(drawn string) [][]string {
	drawn = strings.NewReplacer("\x1b[?25l", "", "\x1b[?25h", "").Replace(drawn)
	var out [][]string
	for _, part := range regexp.MustCompile(`\x1b\[\d+A`).Split(drawn, -1) {
		part = strings.ReplaceAll(part, "\r\x1b[2K", "")
		lines := strings.Split(strings.TrimSuffix(part, "\r\n"), "\r\n")
		out = append(out, lines)
	}
	return out
}

func TestPicker(t *testing.T) {
	keyPicker := setup.Picker{Title: "Agents to set up", Mode: setup.PickKeys}
	ctx := context.Background()

	t.Run("SPEC-Setup-001-AC-33 the picker ticks with Space and never ticks what can't have a Hook", func(t *testing.T) {
		var out bytes.Buffer
		got, err := keyPicker.Pick(ctx, typed(keyDown, " ", keyDown, " ", keyEnter), &out, abu())
		if err != nil || !slices.Equal(got, []string{"a"}) {
			t.Fatalf("Pick returned %q, %v; want [a]", got, err)
		}
		shown := frames(out.String())
		if len(shown) != 6 {
			t.Fatalf("the picker drew %d frames; want 6, the first and one per key:\n%q", len(shown), out.String())
		}
		wantFirst := []string{
			"Agents to set up",
			"↑↓ or j/k move · Space ticks · a ticks all · Enter goes on · q cancels",
			"",
			"❯ ◉ Agent A  detected",
			"  ◉ Agent B  hook installed",
			"  – Agent U  not supported: Agent U has no hooks.",
		}
		if !slices.Equal(shown[0], wantFirst) {
			t.Errorf("the first frame is\n%s\nwant\n%s", strings.Join(shown[0], "\n"), strings.Join(wantFirst, "\n"))
		}
		if last := strings.Join(shown[5], "\n"); !strings.Contains(last, "\n  ◉ Agent A") || !strings.Contains(last, "\n  ◯ Agent B") || !strings.Contains(last, "\n❯ – Agent U") {
			t.Errorf("the last frame is\n%s\nwant A ticked, B unticked, and the cursor on U, which can't be ticked", last)
		}

		// With colour: the title bold, the help dim, the cursor cyan, a tick green, the line under
		// the cursor bold and what is known of an item dim.
		out.Reset()
		colour := setup.Picker{Title: "Agents to set up", Mode: setup.PickKeys, Style: ui.Style{Color: true}}
		if _, err := colour.Pick(ctx, typed(keyEnter), &out, abu()); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"\x1b[1mAgents to set up\x1b[0m\r\n",
			"\x1b[2m↑↓ or j/k move · Space ticks · a ticks all · Enter goes on · q cancels\x1b[0m\r\n",
			"\x1b[36m❯\x1b[0m \x1b[32m◉\x1b[0m \x1b[1mAgent A\x1b[0m  \x1b[2mdetected\x1b[0m\r\n",
			"  \x1b[32m◉\x1b[0m Agent B  \x1b[2mhook installed\x1b[0m\r\n",
			"  \x1b[2m–\x1b[0m Agent U  \x1b[2mnot supported: Agent U has no hooks.\x1b[0m\r\n",
		} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("the frame with colour has no %q:\n%q", want, out.String())
			}
		}
		if !strings.HasPrefix(out.String(), "\x1b[?25l") || !strings.HasSuffix(out.String(), "\x1b[?25h") {
			t.Error("the picker didn't hide the cursor while it ran, or didn't show it again")
		}

		// j and k move too, the cursor stops at the ends, and a line never runs past the width.
		out.Reset()
		narrow := setup.Picker{Title: "Agents to set up", Mode: setup.PickKeys, Width: 30}
		got, err = narrow.Pick(ctx, typed(keyUp, "j", "j", "j", "k", " ", keyEnter), &out, abu())
		if err != nil || !slices.Equal(got, []string{"a"}) {
			t.Errorf("j, j, j, k and Space: Pick returned %q, %v; want [a] (B unticked)", got, err)
		}
		for _, frame := range frames(out.String()) {
			for _, line := range frame {
				if n := utf8.RuneCountInString(line); n >= 30 {
					t.Errorf("a line of %d characters in a terminal 30 wide: %q", n, line)
				}
			}
		}
		// With colour too: the line is cut before it is styled, so each code is closed on its line.
		out.Reset()
		narrowColour := setup.Picker{Title: "Agents to set up", Mode: setup.PickKeys, Width: 30, Style: ui.Style{Color: true}}
		if _, err := narrowColour.Pick(ctx, typed(keyEnter), &out, abu()); err != nil {
			t.Fatal(err)
		}
		for _, frame := range frames(out.String()) {
			for _, line := range frame {
				line = strings.TrimPrefix(strings.TrimSuffix(line, "\x1b[?25h"), "\x1b[?25l")
				opened, closed := strings.Count(line, "\x1b[")-strings.Count(line, "\x1b[0m"), strings.Count(line, "\x1b[0m")
				if n := ui.Cells(line); n >= 30 || opened != closed {
					t.Errorf("with colour, a line of %d columns in a terminal 30 wide, %d codes opened and %d closed: %q", n, opened, closed, line)
				}
				if strings.Contains(line, "m\x1b[0m") && strings.Contains(line, "\x1b[2m\x1b[0m") {
					t.Errorf("a style around nothing: %q", line)
				}
			}
		}
		// A key that means nothing, and an escape sequence of another key, change nothing.
		out.Reset()
		got, err = keyPicker.Pick(ctx, typed("x", "\x1b[C", "\x1b[1;5D", keyEnter), &out, abu())
		if err != nil || !slices.Equal(got, []string{"a", "b"}) {
			t.Errorf("other keys: Pick returned %q, %v; want [a b]", got, err)
		}
	})

	t.Run("SPEC-Setup-001-AC-34 a ticks all, and Esc, q or Ctrl+C cancel", func(t *testing.T) {
		none := abu()
		none[0].Ticked, none[1].Ticked = false, false
		var out bytes.Buffer
		got, err := keyPicker.Pick(ctx, typed("a", keyEnter), &out, none)
		if err != nil || !slices.Equal(got, []string{"a", "b"}) {
			t.Errorf("a, Enter: Pick returned %q, %v; want [a b], never u", got, err)
		}
		for _, cancel := range []string{keyEsc, "q", keyCtrlC} {
			got, err := keyPicker.Pick(ctx, typed(" ", cancel, keyEnter), &out, abu())
			if !errors.Is(err, cli.ErrInterrupted) || got != nil {
				t.Errorf("%q: Pick returned %q, %v; want nothing and the interrupt error", cancel, got, err)
			}
		}
		// Keys typed so fast that they come in one read are each a key.
		got, err = keyPicker.Pick(ctx, typed(keyDown+" "+keyEnter), &out, abu())
		if err != nil || !slices.Equal(got, []string{"a"}) {
			t.Errorf("keys in one read: Pick returned %q, %v; want [a]", got, err)
		}
		// The input ends: nothing is picked.
		if got, err := keyPicker.Pick(ctx, typed(" "), &out, abu()); !errors.Is(err, cli.ErrInterrupted) || got != nil {
			t.Errorf("input that ends: Pick returned %q, %v; want nothing and the interrupt error", got, err)
		}
		// A lone Esc with nothing after it cancels once it has waited for the rest of a sequence;
		// a sequence that has begun waits for its end, however late that comes.
		if got, err := keyPicker.Pick(ctx, &escThenNothing{}, &out, abu()); !errors.Is(err, cli.ErrInterrupted) || got != nil {
			t.Errorf("a lone Esc: Pick returned %q, %v; want nothing and the interrupt error", got, err)
		}
		got, err = keyPicker.Pick(ctx, typed("\x1b[", "B", " ", keyEnter), &out, abu())
		if err != nil || !slices.Equal(got, []string{"a"}) {
			t.Errorf("an arrow key in two reads: Pick returned %q, %v; want [a]", got, err)
		}
		// Nothing to pick: nothing shown, nothing read.
		out.Reset()
		if got, err := keyPicker.Pick(ctx, &blocked{}, &out, nil); err != nil || len(got) != 0 || out.Len() != 0 {
			t.Errorf("no items: Pick returned %q, %v, and drew %q; want nothing at once", got, err, out.String())
		}
		// Ctrl+C as a signal ends the context.
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if got, err := keyPicker.Pick(cancelled, &blocked{}, &out, abu()); !errors.Is(err, context.Canceled) || got != nil {
			t.Errorf("a cancelled context: Pick returned %q, %v; want nothing and context.Canceled", got, err)
		}
	})

	t.Run("SPEC-Setup-001-AC-35 the line-mode picker is a numbered list", func(t *testing.T) {
		lines := setup.Picker{Title: "Agents to set up", Mode: setup.PickLines}
		items := []setup.PickItem{{ID: "a", Name: "Agent A"}, {ID: "b", Name: "Agent B"}, {ID: "c", Name: "Agent C"}}
		var out bytes.Buffer
		got, err := lines.Pick(ctx, strings.NewReader("1 3\n9\nall\nnone\n2\n\n"), &out, items)
		if err != nil || !slices.Equal(got, []string{"b"}) {
			t.Fatalf("Pick returned %q, %v; want [b]", got, err)
		}
		// The answers aren't echoed here as a terminal would: each list follows the prompt.
		lists := regexp.MustCompile(`Agents to set up:\n((?:  \d .*\n)+)`).FindAllStringSubmatch(out.String(), -1)
		var states []string
		for _, l := range lists {
			states = append(states, strings.Join(regexp.MustCompile(`[◉◯]`).FindAllString(l[1], -1), ""))
		}
		// Shown first, then after each change: 1 and 3 ticked, all, none, 2.
		if want := []string{"◯◯◯", "◉◯◉", "◉◉◉", "◯◯◯", "◯◉◯"}; !slices.Equal(states, want) {
			t.Errorf("the lists shown tick %q; want %q:\n%s", states, want, out.String())
		}
		if !strings.Contains(out.String(), "  1 ◯ Agent A\n") {
			t.Errorf("the list is not numbered as expected:\n%s", out.String())
		}
		if !strings.Contains(out.String(), "9 isn't on the list.") {
			t.Errorf("a number that isn't on the list is not named:\n%s", out.String())
		}

		got, err = lines.Pick(ctx, strings.NewReader("1\nq\n"), &out, items)
		if !errors.Is(err, cli.ErrInterrupted) || got != nil {
			t.Errorf("q: Pick returned %q, %v; want nothing and the interrupt error", got, err)
		}
		// One that can't have a Hook can't be picked; Windows line ends and odd spacing are read.
		out.Reset()
		got, err = lines.Pick(ctx, strings.NewReader("3\r\n ALL \r\n\r\n"), &out, abu())
		if err != nil || !slices.Equal(got, []string{"a", "b"}) || !strings.Contains(out.String(), "3 can't be picked: Agent U is not supported.") {
			t.Errorf("Pick returned %q, %v, and said\n%s\nwant [a b] and why 3 can't be picked", got, err, out.String())
		}
		if !strings.Contains(out.String(), "  3 – Agent U  not supported: Agent U has no hooks.\n") {
			t.Errorf("the line-mode list doesn't say why U can't be picked:\n%s", out.String())
		}
		// The input ends before an empty line: nothing is picked.
		if got, err := lines.Pick(ctx, strings.NewReader("1"), &out, items); !errors.Is(err, cli.ErrInterrupted) || got != nil {
			t.Errorf("input that ends: Pick returned %q, %v; want nothing and the interrupt error", got, err)
		}
	})

	t.Run("SPEC-Setup-001-AC-36 the uninstall picker ticks only the Agents that have a Hook", func(t *testing.T) {
		hooked, plain := fakeJSON(), fakeLine()
		unsupported := &setuptest.Fake{ID: "fake-none", Name: "Fake None", Format: edit.FormatJSON, File: ".fake-none/x.json", Why: "Fake None has no hooks."}
		b := newBox(t, hooked, plain, unsupported)
		b.onPath = true
		if got := b.run(t, "setup", "--agents", "fake-json", "--yes"); got.exit != 0 {
			t.Fatalf("setup: exit %d, stderr %q", got.exit, got.stderr)
		}
		sys, cmd := b.system(), setup.HookCommand{Exe: b.program()}
		items := setup.UninstallItems(ctx, sys, cmd, b.fakes)
		var ticked, ids []string
		for _, it := range items {
			ids = append(ids, it.ID)
			if it.Ticked {
				ticked = append(ticked, it.ID)
			}
		}
		if !slices.Equal(ids, []string{"fake-json", "fake-line", "fake-none"}) || !slices.Equal(ticked, []string{"fake-json"}) {
			t.Errorf("the uninstall picker lists %q with %q ticked; want every Agent, and only fake-json ticked", ids, ticked)
		}
		if items[2].Unsupported != "Fake None has no hooks." {
			t.Errorf("the unsupported Agent is %+v; want its reason", items[2])
		}
		if got, err := keyPicker.Pick(ctx, typed(keyEnter), io.Discard, items); err != nil || !slices.Equal(got, []string{"fake-json"}) {
			t.Errorf("Enter at once: Pick returned %q, %v; want [fake-json]", got, err)
		}

		// Setup's picker ticks what is detected or has the Hook (D10): both fakes are detected.
		items = setup.SetupItems(ctx, sys, cmd, b.fakes)
		ticked = nil
		for _, it := range items {
			if it.Ticked {
				ticked = append(ticked, it.ID)
			}
		}
		if !slices.Equal(ticked, []string{"fake-json", "fake-line"}) || !strings.Contains(items[0].About, "hook installed") {
			t.Errorf("setup's picker ticks %q, and says of fake-json %q; want both detected ticked, fake-json's hook named", ticked, items[0].About)
		}
	})
}

// The picker in the commands, at a terminal that reads lines: the box types the answers.
func TestPickerInCommands(t *testing.T) {
	hooked := func(t *testing.T, b box, name string) bool {
		t.Helper()
		return bytes.Contains(b.read(t, name), []byte("notify"))
	}

	t.Run("SPEC-Setup-001-AC-33 setup's picker sets up what is ticked and takes the hook out of what is unticked", func(t *testing.T) {
		b := newBox(t, fakeJSON(), fakeLine())
		b.onPath = true
		if got := b.run(t, "setup", "--agents", "fake-json", "--yes"); got.exit != 0 {
			t.Fatalf("setup: exit %d, stderr %q", got.exit, got.stderr)
		}
		// Both are ticked: fake-json has the Hook, fake-line is detected. 1 unticks fake-json.
		b.answer = "1\n\n"
		got := b.run(t, "setup")
		if got.exit != 0 || !strings.Contains(got.stdout, "✓ Fake Line  installed\n") || !strings.Contains(got.stdout, "✓ Fake JSON  removed\n") {
			t.Errorf("setup with 1 unticked: exit %d, stdout\n%s\nstderr\n%s\nwant fake-line set up and fake-json's hook taken out", got.exit, got.stdout, got.stderr)
		}
		if !strings.Contains(got.stderr, "  1 ◉ Fake JSON  detected, hook installed\n") || strings.Contains(got.stderr, "Apply these changes?") {
			t.Errorf("setup's picker said\n%s\nwant fake-json ticked with its hook named, and no question after Enter", got.stderr)
		}
		if hooked(t, b, fakeJSON().File) || !hooked(t, b, fakeLine().File) {
			t.Error("the files don't hold what was picked: fake-line's hook only")
		}

		// An Agent that runs the Hooks of one whose Hook is being taken out gets its own (D8, D10).
		runner := &setuptest.Fake{ID: "fake-runner", Name: "Fake Runner", Format: edit.FormatJSON, Argv: true, File: ".fake-runner/settings.json", Also: []string{"fake-json"}}
		b = newBox(t, fakeJSON(), runner)
		b.run(t, "setup", "--agents", "fake-json", "--yes")
		b.answer = "1\n\n"
		if got := b.run(t, "setup"); got.exit != 0 || !strings.Contains(got.stdout, "✓ Fake JSON    removed\n") || !strings.Contains(got.stdout, "✓ Fake Runner  installed\n") {
			t.Errorf("setup with fake-json unticked: exit %d, stdout\n%s\nwant fake-json's hook out, and fake-runner's own in", got.exit, got.stdout)
		}

		// --json can't be answered in the picker: refused before it opens, as without it (Q3).
		b.answer = "\n"
		if got := b.run(t, "setup", "--json"); got.exit != 2 || !strings.Contains(got.stderr, "--json needs --yes") || strings.Contains(got.stderr, "Agents to set up") {
			t.Errorf("setup --json: exit %d, stderr %q; want 2 and E_USAGE before any picker", got.exit, got.stderr)
		}

		// An Agent that isn't installed can be ticked, and is skipped, as with --all (Q4).
		b = newBox(t, fakeJSON(), fakeLine())
		b.onPath = true
		if err := os.RemoveAll(filepath.Dir(b.path(fakeLine().File))); err != nil {
			t.Fatal(err)
		}
		b.answer = "all\n\n"
		if got := b.run(t, "setup"); got.exit != 0 || got.stderr == "" || !strings.Contains(got.stdout, "✓ Fake JSON  installed\n") || strings.Contains(got.stdout, "Fake Line") {
			t.Errorf("setup with all ticked: exit %d, stdout\n%s\nwant fake-json set up, and fake-line, not installed, skipped", got.exit, got.stdout)
		}

		// Nothing ticked and no hook to take out: nothing to do.
		b = newBox(t, fakeJSON())
		b.answer = "1\n\n"
		if got := b.run(t, "setup"); got.exit != 0 || got.stdout != "Nothing changed.\n" || b.read(t, fakeJSON().File) != nil {
			t.Errorf("setup with nothing ticked: exit %d, stdout %q; want 0 and only \"Nothing changed.\"", got.exit, got.stdout)
		}
	})

	t.Run("SPEC-Setup-001-AC-34 cancelling the picker writes nothing, and the command exits 130", func(t *testing.T) {
		b := newBox(t, fakeJSON(), fakeLine())
		b.onPath = true
		b.run(t, "setup", "--agents", "fake-json", "--yes")
		before := b.read(t, fakeJSON().File)
		for _, answer := range []string{"q\n", "2\n"} { // q, and input that ends before Enter
			b.answer = answer
			for _, command := range []string{"setup", "uninstall"} {
				got := b.run(t, command)
				if got.exit != 130 || got.stdout != "" || strings.Contains(got.stderr, "agentbell:") {
					t.Errorf("%s answered %q: exit %d, stdout %q, stderr\n%s\nwant 130 and no result", command, answer, got.exit, got.stdout, got.stderr)
				}
			}
		}
		if !bytes.Equal(b.read(t, fakeJSON().File), before) || b.read(t, fakeLine().File) != nil {
			t.Error("a cancelled picker wrote")
		}
	})

	t.Run("SPEC-Setup-001-AC-36 uninstall's picker takes the hooks out of what is ticked", func(t *testing.T) {
		b := newBox(t, fakeJSON(), fakeLine())
		b.onPath = true
		b.run(t, "setup", "--all", "--yes")
		b.answer = "2\n\n" // both have the Hook and are ticked: 2 unticks fake-line
		got := b.run(t, "uninstall")
		if got.exit != 0 || !strings.Contains(got.stdout, "✓ Fake JSON  removed\n") || strings.Contains(got.stdout, "Fake Line") {
			t.Errorf("uninstall with 2 unticked: exit %d, stdout\n%s\nstderr\n%s\nwant fake-json's hook only taken out", got.exit, got.stdout, got.stderr)
		}
		if hooked(t, b, fakeJSON().File) || !hooked(t, b, fakeLine().File) {
			t.Error("the files don't hold what was picked: fake-line's hook only")
		}

		// Nothing ticked: nothing to remove.
		b.answer = "2\n\n"
		if got := b.run(t, "uninstall"); got.exit != 0 || !strings.Contains(got.stdout, "Nothing to remove.\n") || !hooked(t, b, fakeLine().File) {
			t.Errorf("uninstall with nothing ticked: exit %d, stdout %q; want 0 and \"Nothing to remove.\"", got.exit, got.stdout)
		}

		// Enter in the picker doesn't answer for --purge, which the picker doesn't show.
		purged := 0
		b.purged = &purged
		b.answer = "\nn\n"
		got = b.run(t, "uninstall", "--purge")
		if got.exit != 0 || !strings.Contains(got.stdout, "Also to delete: ") || !strings.Contains(got.stdout, "Nothing changed.") || purged != 0 || !hooked(t, b, fakeLine().File) {
			t.Errorf("uninstall --purge answered n: exit %d, stdout\n%s\nwant the question, and nothing deleted", got.exit, got.stdout)
		}
		b.answer = "\ny\n"
		if got := b.run(t, "uninstall", "--purge"); got.exit != 0 || !strings.Contains(got.stdout, "✓ Fake Line  removed") || purged != 1 {
			t.Errorf("uninstall --purge answered y: exit %d, stdout\n%s\nwant fake-line's hook out and the purge", got.exit, got.stdout)
		}
	})
}

// escThenNothing is an Esc, and then input that never comes.
type escThenNothing struct{ sent bool }

func (e *escThenNothing) Read(p []byte) (int, error) {
	if !e.sent {
		e.sent = true
		return copy(p, keyEsc), nil
	}
	select {}
}

// blocked is input that never comes.
type blocked struct{}

func (*blocked) Read([]byte) (int, error) { select {} }

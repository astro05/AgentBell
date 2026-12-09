// SPDX-License-Identifier: MIT

package edit_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/astro05/AgentBell/internal/setup/edit"
)

// The file of the tests below, as the user has it and as it shall be.
const (
	original = "{\n  \"model\": \"opus\"\n}\n"
	changed  = "{\n  \"model\": \"opus\",\n  \"hooks\": {}\n}\n"
)

// applyOne applies one change to path and returns its result.
func applyOne(path string, before, after []byte, opts edit.ApplyOptions) edit.Result {
	c := edit.Change{Path: path, Format: edit.FormatJSON, Before: before, After: after, Mode: 0o644}
	return edit.Apply([]edit.Change{c}, opts)[0]
}

// settingsFile writes the original file into a new folder and returns its path.
func settingsFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// leftovers lists the temporary files of Apply in path's folder.
func leftovers(t *testing.T, path string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if strings.Contains(e.Name(), ".agentbell-tmp-") && !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names
}

func TestApply(t *testing.T) {
	t.Run("SPEC-Setup-001-AC-09 a file that changed since it was read is not written", func(t *testing.T) {
		path := settingsFile(t)
		const theirs = "{\n  \"model\": \"sonnet\"\n}\n" // the Agent saved its settings meanwhile
		if err := os.WriteFile(path, []byte(theirs), 0o644); err != nil {
			t.Fatal(err)
		}
		r := applyOne(path, []byte(original), []byte(changed), edit.ApplyOptions{})
		if codeOf(r.Err) != edit.CodeFileChanged || r.Backup != "" {
			t.Errorf("Apply returned %v, backup %q; want E_FILE_CHANGED and none", r.Err, r.Backup)
		}
		if got := read(t, path); string(got) != theirs {
			t.Errorf("the file holds %q; want what the Agent wrote, %q", got, theirs)
		}
		if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
			t.Errorf("%d files are in the folder; want the one file, no backup and no temporary file", len(entries))
		}

		// A file that appeared, and one that went away, are changes too.
		fresh := filepath.Join(t.TempDir(), "settings.json")
		if r := applyOne(fresh, []byte(original), []byte(changed), edit.ApplyOptions{}); codeOf(r.Err) != edit.CodeFileChanged {
			t.Errorf("a file that went away: Apply returned %v; want E_FILE_CHANGED", r.Err)
		}
		if r := applyOne(path, nil, []byte(changed), edit.ApplyOptions{}); codeOf(r.Err) != edit.CodeFileChanged {
			t.Errorf("a file that appeared: Apply returned %v; want E_FILE_CHANGED", r.Err)
		}
	})

	t.Run("SPEC-Setup-001-AC-10 a write that fails leaves the old file whole and no temporary file", func(t *testing.T) {
		// The temporary file can't be made: a folder has its name. That works on every OS, where a
		// read-only folder doesn't (Windows writes into one all the same).
		path := settingsFile(t)
		inTheWay := path + ".agentbell-tmp-" + strconv.Itoa(os.Getpid())
		if err := os.Mkdir(inTheWay, 0o700); err != nil {
			t.Fatal(err)
		}
		r := applyOne(path, []byte(original), []byte(changed), edit.ApplyOptions{})
		var coded *edit.Error
		if !errors.As(r.Err, &coded) || coded.Code != edit.CodeFileWrite || !strings.HasPrefix(coded.Message, "the file can't be written: ") || strings.Contains(coded.Message, path) {
			t.Errorf("Apply returned %v; want E_FILE_WRITE with the system's reason and without the path", r.Err)
		}
		if got := read(t, path); string(got) != original {
			t.Errorf("the file holds %q; want it as it was", got)
		}
		// The backup that this run wrote stays: it is a true copy.
		if got := read(t, path+edit.BackupSuffix); string(got) != original || r.Backup != path+edit.BackupSuffix {
			t.Errorf("the backup holds %q, the result names %q; want the original and its path", got, r.Backup)
		}
		if left := leftovers(t, path); len(left) != 0 {
			t.Errorf("temporary files are left: %q", left)
		}

		// The rename fails, after the temporary file is written.
		path = settingsFile(t)
		edit.FailRename(t, &os.LinkError{Op: "rename", Old: "a", New: "b", Err: errors.New("the disk is full")})
		r = applyOne(path, []byte(original), []byte(changed), edit.ApplyOptions{})
		// The backup is written the same way, so it is the step that fails here.
		if !errors.As(r.Err, &coded) || coded.Code != edit.CodeFileWrite || coded.Message != "the backup can't be written: the disk is full" {
			t.Errorf("a rename that fails: Apply returned %v; want E_FILE_WRITE with the reason", r.Err)
		}
		if got := read(t, path); string(got) != original {
			t.Errorf("a rename that fails: the file holds %q; want it as it was", got)
		}
		if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
			t.Errorf("a rename that fails: %d files are in the folder; want the one file", len(entries))
		}
		// The same for a file that needs no backup: the rename over the file itself.
		c := edit.Change{Path: path, Format: edit.FormatJSON, Before: []byte(original), After: []byte(changed), NoBackup: true}
		r = edit.Apply([]edit.Change{c}, edit.ApplyOptions{})[0]
		if !errors.As(r.Err, &coded) || coded.Message != "the file can't be written: the disk is full" {
			t.Errorf("a rename over the file that fails: Apply returned %v; want E_FILE_WRITE with the reason", r.Err)
		}
		if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 || string(read(t, path)) != original {
			t.Errorf("a rename over the file that fails: the folder has %d files and the file holds %q; want one and the original", len(entries), read(t, path))
		}
	})

	t.Run("SPEC-Setup-001-AC-10 a folder that can't be written (Unix)", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("a read-only folder stops nobody here")
		}
		path := settingsFile(t)
		dir := filepath.Dir(path)
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		r := applyOne(path, []byte(original), []byte(changed), edit.ApplyOptions{})
		if codeOf(r.Err) != edit.CodeFileWrite || !strings.Contains(r.Err.Error(), "permission denied") {
			t.Errorf("Apply returned %v; want E_FILE_WRITE with the system's reason", r.Err)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 1 || string(read(t, path)) != original {
			t.Errorf("the folder has %d files and the file holds %q; want one and the original", len(entries), read(t, path))
		}
	})

	t.Run("SPEC-Setup-001-AC-12 one backup, with the file's bytes and mode, never written again", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Windows has no file modes")
		}
		path := settingsFile(t)
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatal(err)
		}
		const again = "{\n  \"model\": \"opus\",\n  \"hooks\": {\"Stop\": []}\n}\n"
		for step, content := range []string{changed, again} {
			before := read(t, path)
			if r := applyOne(path, before, []byte(content), edit.ApplyOptions{}); r.Err != nil || r.Backup != path+edit.BackupSuffix {
				t.Fatalf("change %d: Apply returned %v, backup %q", step+1, r.Err, r.Backup)
			}
			for _, name := range []string{path, path + edit.BackupSuffix} {
				if info, err := os.Stat(name); err != nil || info.Mode().Perm() != 0o600 {
					t.Errorf("change %d: %s has mode %v (%v); want 0600", step+1, filepath.Base(name), info.Mode().Perm(), err)
				}
			}
			if got := read(t, path+edit.BackupSuffix); string(got) != original {
				t.Errorf("change %d: the backup holds %q; want the original", step+1, got)
			}
		}
		if got := read(t, path); string(got) != again {
			t.Errorf("the file holds %q; want the second change", got)
		}
	})

	t.Run("SPEC-Setup-001-AC-12 a new file gets the mode asked for, and its folders", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "hooks", "deep", "agentbell.sh")
		c := edit.Change{Path: path, Format: edit.FormatOwn, After: []byte("#!/bin/sh\n"), Mode: 0o755}
		if r := edit.Apply([]edit.Change{c}, edit.ApplyOptions{})[0]; r.Err != nil || r.Backup != "" {
			t.Fatalf("Apply returned %v, backup %q; want neither", r.Err, r.Backup)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o755 {
			t.Errorf("the new script has mode %v; want 0755", info.Mode().Perm())
		}
		// An own file is replaced and deleted without a backup.
		c = edit.Change{Path: path, Format: edit.FormatOwn, Before: []byte("#!/bin/sh\n")}
		if r := edit.Apply([]edit.Change{c}, edit.ApplyOptions{})[0]; r.Err != nil || r.Backup != "" {
			t.Errorf("deleting it: Apply returned %v, backup %q; want neither", r.Err, r.Backup)
		}
		if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 0 {
			t.Errorf("%d files are left; want none", len(entries))
		}
	})

	t.Run("SPEC-Setup-001-AC-13 a linked file is changed where it is, and stays a link", func(t *testing.T) {
		home := t.TempDir()
		target := filepath.Join(home, "dotfiles", "settings.json")
		link := filepath.Join(home, "agent", "settings.json")
		for _, dir := range []string{filepath.Dir(target), filepath.Dir(link)} {
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(target, []byte(original), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("this machine doesn't let the test make a link: %v", err)
		}
		isLink := func(step string) {
			t.Helper()
			info, err := os.Lstat(link)
			to, _ := os.Readlink(link)
			if err != nil || info.Mode()&os.ModeSymlink == 0 || to != target {
				t.Errorf("%s: %s is %v, pointing to %q (%v); want a link to %q", step, link, info.Mode(), to, err, target)
			}
		}

		if r := applyOne(link, []byte(original), []byte(changed), edit.ApplyOptions{}); r.Err != nil || r.Backup != link+edit.BackupSuffix {
			t.Fatalf("setup: Apply returned %v, backup %q", r.Err, r.Backup)
		}
		isLink("after setup")
		if got := read(t, target); string(got) != changed {
			t.Errorf("after setup the linked file holds %q; want the change", got)
		}
		c := edit.Change{Path: link, Format: edit.FormatJSON, Before: []byte(changed), After: []byte(original), NoBackup: true}
		if r := edit.Apply([]edit.Change{c}, edit.ApplyOptions{})[0]; r.Err != nil || r.Backup != "" {
			t.Fatalf("uninstall: Apply returned %v, backup %q; want neither", r.Err, r.Backup)
		}
		isLink("after uninstall")
		if got := read(t, target); string(got) != original {
			t.Errorf("after uninstall the linked file holds %q; want the original", got)
		}
		// A link to a file that isn't there yet: the file is made where the link points.
		later := filepath.Join(home, "dotfiles", "later", "hooks.json")
		dangling := filepath.Join(home, "agent", "hooks.json")
		if err := os.Symlink(later, dangling); err != nil {
			t.Fatal(err)
		}
		if r := applyOne(dangling, nil, []byte(changed), edit.ApplyOptions{}); r.Err != nil {
			t.Fatalf("a link without a target: Apply returned %v", r.Err)
		}
		if info, err := os.Lstat(dangling); err != nil || info.Mode()&os.ModeSymlink == 0 || string(read(t, later)) != changed {
			t.Errorf("a link without a target: the link is %v (%v), its target holds %q; want the link kept and the change at its target", info, err, read(t, later))
		}
		if err := os.RemoveAll(filepath.Dir(later)); err != nil {
			t.Fatal(err)
		}
		if entries, _ := os.ReadDir(filepath.Dir(target)); len(entries) != 1 {
			t.Errorf("%d files are next to the linked file; want it alone", len(entries))
		}
	})

	t.Run("SPEC-Setup-001-AC-14 a dry run says what would happen and writes nothing", func(t *testing.T) {
		path := settingsFile(t)
		blockWrites(t, path)
		r := applyOne(path, []byte(original), []byte(changed), edit.ApplyOptions{DryRun: true})
		if r.Err != nil || r.Backup != path+edit.BackupSuffix {
			t.Errorf("Apply returned %v, backup %q; want no error and the backup it would make", r.Err, r.Backup)
		}
		if got := read(t, path); string(got) != original || read(t, path+edit.BackupSuffix) != nil {
			t.Errorf("the file holds %q and there is a backup: %v; want the original and none", got, read(t, path+edit.BackupSuffix) != nil)
		}
		// What a real run would refuse, a dry run reports too.
		if r := applyOne(path, []byte("other"), []byte(changed), edit.ApplyOptions{DryRun: true}); codeOf(r.Err) != edit.CodeFileChanged {
			t.Errorf("a dry run on a file that changed returned %v; want E_FILE_CHANGED", r.Err)
		}
		if r := applyOne(path, []byte(original), []byte("{ broken"), edit.ApplyOptions{DryRun: true}); codeOf(r.Err) != edit.CodeConflict {
			t.Errorf("a dry run of a change that isn't JSON returned %v; want E_CONFLICT", r.Err)
		}
	})

	t.Run("SPEC-Setup-001-AC-04 a change that doesn't parse as its format is never written", func(t *testing.T) {
		for format, broken := range map[edit.Format]string{
			edit.FormatJSON:  "{\n  // a comment\n  \"a\": 1\n}",
			edit.FormatJSONC: "{ \"a\": ",
			edit.FormatTOML:  "a = \n",
			edit.FormatYAML:  "a: 1\na: 2\n",
		} {
			path := settingsFile(t)
			c := edit.Change{Path: path, Format: format, Before: []byte(original), After: []byte(broken)}
			r := edit.Apply([]edit.Change{c}, edit.ApplyOptions{})[0]
			if codeOf(r.Err) != edit.CodeConflict || strings.Contains(r.Err.Error(), "a comment") {
				t.Errorf("%s: Apply returned %v; want E_CONFLICT, without the content", format, r.Err)
			}
			if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 || string(read(t, path)) != original {
				t.Errorf("%s: the folder has %d files and the file holds %q; want one and the original", format, len(entries), read(t, path))
			}
		}
	})
}

// blockWrites makes every write of Apply for path fail: folders have the names of its backup's
// and its own temporary file.
func blockWrites(t *testing.T, path string) {
	t.Helper()
	for _, name := range []string{path, path + edit.BackupSuffix} {
		if err := os.Mkdir(name+".agentbell-tmp-"+strconv.Itoa(os.Getpid()), 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

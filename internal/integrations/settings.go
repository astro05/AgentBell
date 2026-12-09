// SPDX-License-Identifier: MIT

package integrations

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/tailscale/hujson"

	"github.com/astro05/AgentBell/internal/setup"
)

// settings reads an Agent's JSON or JSONC file as a tree, for the settings AgentBell only reads
// (own notifications, switches); nil when there is no such file or it can't be read.
func settings(sys setup.System, path string) map[string]any {
	b, err := sys.File(path)
	if err != nil || b == nil {
		return nil
	}
	b, err = hujson.Standardize(bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF}))
	if err != nil {
		return nil
	}
	var tree map[string]any
	if json.Unmarshal(b, &tree) != nil {
		return nil
	}
	return tree
}

// setting is the value at the keys of tree; nil when there is none.
func setting(tree map[string]any, keys ...string) any {
	var at any = tree
	for _, key := range keys {
		obj, ok := at.(map[string]any)
		if !ok {
			return nil
		}
		at = obj[key]
	}
	return at
}

// isFalse and isTrue report whether a setting is set to false, or to true.
func isFalse(v any) bool { b, ok := v.(bool); return ok && !b }
func isTrue(v any) bool  { b, ok := v.(bool); return ok && b }

// detectDir is the Detect of an Agent found by a program on PATH, with its version, or else by
// one of its folders.
func detectDir(ctx context.Context, sys setup.System, program string, versionArgv []string, dirs ...string) setup.Detection {
	if program != "" {
		if _, err := sys.LookPath(program); err == nil {
			found := setup.Detection{Installed: true, Evidence: program + " on PATH"}
			if versionArgv != nil {
				found.Version = sys.Version(ctx, versionArgv)
			}
			return found
		}
	}
	for _, dir := range dirs {
		if info, err := sys.Stat(dir); err == nil && info.IsDir() {
			return setup.Detection{Installed: true, Evidence: dir + " exists"}
		}
	}
	return setup.Detection{}
}

// present reports whether an Agent is on this machine: its program on PATH, or one of its folders.
func present(sys setup.System, program string, dirs ...string) bool {
	if _, err := sys.LookPath(program); err == nil {
		return true
	}
	for _, dir := range dirs {
		if info, err := sys.Stat(dir); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}

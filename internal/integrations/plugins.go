// SPDX-License-Identifier: MIT

package integrations

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf16"

	"github.com/astro05/AgentBell/internal/alert"
	"github.com/astro05/AgentBell/internal/setup"
)

// The plugin templates of OpenCode and Amp (D10). Each starts with the line "// AgentBell plugin:
// managed by agentbell setup; remove with agentbell uninstall."
//
//go:embed plugins/*.js.tmpl
var pluginTemplates embed.FS

// exePlaceholder stands in each template for the agentbell path, as a JavaScript string.
const exePlaceholder = "AGENTBELL_EXE"

// plugin is the template name with exe put in as a JSON string literal.
func plugin(name, exe string) []byte {
	b, err := pluginTemplates.ReadFile("plugins/" + name)
	if err != nil {
		panic(err) // embedded at build time
	}
	return []byte(strings.Replace(string(b), exePlaceholder, jsString(exe), 1))
}

// pluginStale reports whether the program a plugin of AgentBell's runs is gone (stale); false
// for a file that isn't such a plugin.
func pluginStale(sys setup.System, now []byte) bool {
	_, rest, ok := strings.Cut(string(now), "\nconst exe = ")
	if !ok {
		return false
	}
	literal, _, _ := strings.Cut(rest, ";\n")
	var exe string
	return json.Unmarshal([]byte(literal), &exe) == nil && gone(sys, exe)
}

// jsString is s as a JSON string literal of ASCII characters only: every other character as
// \u escapes, so the path survives whatever encoding the host reads the file in (EC-18).
func jsString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r > 0x7e:
			for _, unit := range utf16.Encode([]rune{r}) {
				fmt.Fprintf(&b, `\u%04x`, unit)
			}
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// pluginMap is Map for a plugin's Hook: the session and, for waiting, the message from the JSON
// argument the plugin passes (§3.2); the Hook's Event stands whatever the argument is (D1).
func pluginMap(in alert.HookInput) alert.Mapped {
	out := alert.Mapped{Event: in.Event}
	if out.Event == "" {
		out.Event = alert.EventDone
	}
	var arg struct {
		Session any `json:"session"`
		Message any `json:"message"`
		Folder  any `json:"cwd"`
	}
	if json.Unmarshal(in.Payload, &arg) == nil {
		out.Session, _ = arg.Session.(string)
		out.Folder, _ = arg.Folder.(string)
		if out.Event == alert.EventWaiting {
			out.Message, _ = arg.Message.(string)
		}
	}
	return out
}

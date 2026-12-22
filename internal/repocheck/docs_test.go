// SPDX-License-Identifier: MIT

package repocheck

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// markdownSections splits a Markdown file into its sections: heading text → the text under it,
// up to the next heading of the same or a higher level (so a section holds its subsections).
func markdownSections(text string) map[string]string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	heading := regexp.MustCompile(`(?m)^(#{1,6}) (.+)$`)
	found := heading.FindAllStringSubmatchIndex(text, -1)
	sections := map[string]string{}
	for i, m := range found {
		level := m[3] - m[2]
		end := len(text)
		for _, next := range found[i+1:] {
			if next[3]-next[2] <= level {
				end = next[0]
				break
			}
		}
		sections[strings.TrimSpace(text[m[4]:m[5]])] = text[m[1]:end]
	}
	return sections
}

func readDoc(t *testing.T, name string) map[string]string {
	t.Helper()
	return markdownSections(readFile(t, name))
}

// lacking returns the texts of want that section doesn't contain.
func lacking(section string, want ...string) []string {
	var missing []string
	for _, w := range want {
		if !strings.Contains(section, w) {
			missing = append(missing, w)
		}
	}
	return missing
}

func TestDocs(t *testing.T) {
	readme := readDoc(t, "README.md")

	t.Run("SPEC-Distribution-001-AC-44 README has Tray, Uninstall says the tray closes, Update says how to go back; the first tray release says so too", func(t *testing.T) {
		if m := lacking(readme["Tray"], "agentbell tray", "agentbell setup", "--autostart off", "--autostart on", "--stop", "Go to", "VS Code", "Windows Terminal", "GNOME on Wayland", "macOS", "Automation"); len(m) > 0 {
			t.Errorf("README.md Tray lacks %q", m)
		}
		if m := lacking(readme["Uninstall"], "closes the tray"); len(m) > 0 {
			t.Errorf("README.md Uninstall lacks %q", m)
		}
		if m := lacking(readme["Update"], "go back to a version without the tray", "agentbell uninstall --all", "with the newer version first"); len(m) > 0 {
			t.Errorf("README.md Update lacks %q", m)
		}
		// The first release with the Tray that users get: v1.2.1 (v1.2.0 was published as
		// 1.2.0-rc.1 and withdrawn to a pre-release). Its header goes above the changelog.
		if m := lacking(readFile(t, ".github/release-notes/v1.2.1.md"), "`agentbell tray`", "opt-in", "`agentbell uninstall --all` with this version first"); len(m) > 0 {
			t.Errorf(".github/release-notes/v1.2.1.md lacks %q", m)
		}
		if m := lacking(readFile(t, ".github/workflows/release.yml"), `header=".github/release-notes/${TAG%%-*}.md"`, `cat "$header"`, "cat dist/CHANGELOG.md", "--notes-file"); len(m) > 0 {
			t.Errorf("release.yml doesn't put the release's header above the changelog: lacks %q", m)
		}
	})

	t.Run("SPEC-Alert-002-AC-23 README has Phone alerts: the commands, the settings, what the server sees; and no new module", func(t *testing.T) {
		section := readme["Phone alerts"]
		if m := lacking(section, "`agentbell phone`", "`agentbell phone on`", "`agentbell phone off`", "`agentbell phone regenerate`", "ntfy",
			"phone.events.done", "phone.showProject", "phone.server", "What the server can see", "works like a password",
			"Never", "your code", "your prompts"); len(m) > 0 {
			t.Errorf("README.md Phone alerts lacks %q", m)
		}
		// Phone alerts came with the standard library and the modules AgentBell had (DEC-001).
		var modules []string
		for _, line := range strings.Split(readFile(t, "go.mod"), "\n") {
			fields := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "require "))
			if len(fields) >= 2 && strings.Contains(fields[0], "/") && strings.HasPrefix(fields[1], "v") {
				modules = append(modules, fields[0])
			}
		}
		want := []string{
			"git.sr.ht/~jackmordaunt/go-toast/v2", "github.com/ebitengine/purego", "github.com/goccy/go-yaml", "github.com/godbus/dbus/v5",
			"github.com/pelletier/go-toml/v2", "github.com/tailscale/hujson", "golang.org/x/sys", "golang.org/x/term", "github.com/go-ole/go-ole",
		}
		if !slices.Equal(modules, want) {
			t.Errorf("go.mod requires %q; want the modules of before Phone alerts, %q", modules, want)
		}
	})

	t.Run("SPEC-Distribution-001-AC-47 the first setup's defaults: README Quick start says so, and the v1.3.0 notes say how to turn each off", func(t *testing.T) {
		if m := lacking(readme["Quick start"], "desktop notifications and the tray"); len(m) > 0 {
			t.Errorf("README.md Quick start lacks %q", m)
		}
		if m := lacking(readFile(t, ".github/release-notes/v1.3.0.md"), "`agentbell setup`", "desktop notifications", "tray", "desktopNotification.enabled false", "agentbell tray --autostart off", "Nothing changes"); len(m) > 0 {
			t.Errorf(".github/release-notes/v1.3.0.md lacks %q", m)
		}
	})

	t.Run("SPEC-001-AC-69 README has Apps and IDEs, built from the acceptance record", func(t *testing.T) {
		text := readFile(t, "README.md")
		if agents, apps := strings.Index(text, "\n## Agents\n"), strings.Index(text, "\n## Apps and IDEs\n"); agents < 0 || apps < agents {
			t.Fatalf("README.md: Apps and IDEs (at %d) doesn't follow Agents (at %d)", apps, agents)
		}
		if m := lacking(readme["Apps and IDEs"], "docs/acceptance/apps.md", "`agentbell status`", "Code tab", "Grok Build desktop app", "Cowork", "cloud", "Restart", "Run by us", "not checked by us"); len(m) > 0 {
			t.Errorf("README.md Apps and IDEs lacks %q", m)
		}
		for _, old := range []string{"Codex CLI", "Antigravity CLI", "GitHub Copilot CLI", "Kimi Code CLI"} {
			if strings.Contains(readme["Agents"], old) {
				t.Errorf("README.md Agents still names %q", old)
			}
		}
		record := readDoc(t, "docs/acceptance/apps.md")
		for _, h := range []string{"Results", "How to run a Form", "The mechanism"} {
			if _, ok := record[h]; !ok {
				t.Errorf("docs/acceptance/apps.md has no section %q", h)
			}
		}
		if m := lacking(record["Results"], "Claude desktop app, Code tab", "VS Code extension", "Codex in the ChatGPT desktop app", "Copilot in VS Code", "OpenCode Desktop",
			"Grok Build desktop app", "Kimi Code Desktop", "Augment for VS Code and IntelliJ", "Devin Desktop", "Kiro IDE", "Antigravity App and Antigravity IDE"); len(m) > 0 {
			t.Errorf("docs/acceptance/apps.md Results lacks the Forms %q", m)
		}
		for _, line := range strings.Split(record["Results"], "\n") {
			if strings.Contains(line, "| run") && !strings.Contains(line, "20") {
				t.Errorf("docs/acceptance/apps.md: a run without its date: %q", line)
			}
		}
	})

	t.Run("SPEC-Distribution-001-AC-48 the v1.4.0 notes say what changes for hooks, apps and IDEs", func(t *testing.T) {
		if m := lacking(readFile(t, ".github/release-notes/v1.4.0.md"), "`agentbell setup`", "macOS and Linux", "outdated", "Codex", "trust", "Restart", "`agentbell status`"); len(m) > 0 {
			t.Errorf(".github/release-notes/v1.4.0.md lacks %q", m)
		}
	})

	t.Run("SPEC-Distribution-001-AC-50 README and the v1.4.0 notes say what the daily look for a newer release does and sends", func(t *testing.T) {
		if m := lacking(readme["Update"], "tray", "once a day", "github.com", "IP address", "version", "update.check false", "Check for updates", "Nothing is installed"); len(m) > 0 {
			t.Errorf("README.md Update lacks %q", m)
		}
		if m := lacking(readme["Does it slow down my agent or send my data anywhere?"], "once a day", "newer release", "update.check false"); len(m) > 0 {
			t.Errorf("README.md FAQ on what leaves the computer lacks %q", m)
		}
		if m := lacking(readFile(t, ".github/release-notes/v1.4.0.md"), "newer release", "once a day", "update.check false", "Older versions"); len(m) > 0 {
			t.Errorf(".github/release-notes/v1.4.0.md lacks %q", m)
		}
	})

	t.Run("SPEC-001-AC-40 README has Install per OS, Agents, Troubleshooting and License; CONTRIBUTING has Adding an Integration", func(t *testing.T) {
		for _, h := range []string{"Install", "macOS", "Linux", "Windows", "Agents", "Troubleshooting", "License"} {
			if _, ok := readme[h]; !ok {
				t.Errorf("README.md has no heading %q", h)
			}
		}
		for _, h := range []string{"macOS", "Linux", "Windows"} {
			if !strings.Contains(readme["Install"], "### "+h) {
				t.Errorf("README.md: %q is not under Install", h)
			}
		}
		if m := lacking(readme["Troubleshooting"], "System Settings › Notifications", "SmartScreen", "Codex", "/hooks"); len(m) > 0 {
			t.Errorf("README.md Troubleshooting lacks %q (the macOS notification permission, SmartScreen, Codex hook trust)", m)
		}
		contributing := readDoc(t, "CONTRIBUTING.md")
		if s, ok := contributing["Adding an Integration"]; !ok || !strings.Contains(s, "setup.Integration") {
			t.Error("CONTRIBUTING.md has no section Adding an Integration that names setup.Integration")
		}
	})

	t.Run("SPEC-Distribution-001-AC-39 README shows the two install scripts only, how to update and uninstall, and how to verify a download", func(t *testing.T) {
		const (
			sh  = "https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.sh"
			ps1 = "https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.ps1"
		)
		installSh, installPs1 := "curl -fsSL "+sh+" | sh", "irm "+ps1+" | iex"
		// In code blocks, as Install's: GitHub gives each a copy button, and copies plain text.
		uninstallSh, uninstallPs1 := "curl -fsSL "+sh+" | sh -s -- --uninstall", "$env:AGENTBELL_UNINSTALL=1; irm "+ps1+" | iex"
		managers := []string{"brew ", "scoop ", "winget ", "npm ", "go install", "go env"}
		present := func(section string) []string {
			var found []string
			for _, w := range managers {
				if strings.Contains(section, w) {
					found = append(found, w)
				}
			}
			return found
		}

		if m := lacking(readme["Install"], installSh, installPs1, "Nothing to install first", "no admin rights"); len(m) > 0 {
			t.Errorf("README.md Install lacks %q", m)
		}
		if m := present(readme["Install"]); len(m) > 0 {
			t.Errorf("README.md Install shows %q; want only the two install scripts", m)
		}
		if m := lacking(readme["Update"], "agentbell update"); len(m) > 0 {
			t.Errorf("README.md Update lacks %q", m)
		}
		if m := lacking(readme["Uninstall"], uninstallSh, uninstallPs1); len(m) > 0 {
			t.Errorf("README.md Uninstall lacks %q", m)
		}
		if m := present(readme["Uninstall"]); len(m) > 0 {
			t.Errorf("README.md Uninstall shows %q; want only the two install scripts", m)
		}
		if m := lacking(readme["Verify a download"],
			"cosign verify-blob checksums.txt --bundle checksums.txt.sigstore.json",
			`--certificate-identity "https://github.com/astro05/AgentBell/.github/workflows/release.yml@refs/tags/`,
			"--certificate-oidc-issuer https://token.actions.githubusercontent.com",
			"gh attestation verify",
			"--repo astro05/AgentBell",
		); len(m) > 0 {
			t.Errorf("README.md Verify a download lacks %q", m)
		}
		if m := lacking(readme["Troubleshooting"], "Gatekeeper", "xattr -d com.apple.quarantine", "SmartScreen", "-ExecutionPolicy Bypass -File"); len(m) > 0 {
			t.Errorf("README.md Troubleshooting lacks %q", m)
		}
	})
}

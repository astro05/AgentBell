// SPDX-License-Identifier: MIT

package repocheck

import (
	"regexp"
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

	t.Run("SPEC-Distribution-001-AC-47 the first setup's defaults: README Quick start says so, and the v1.3.0 notes say how to keep each off", func(t *testing.T) {
		if m := lacking(readme["Quick start"], "desktop notifications and the tray", "`n`"); len(m) > 0 {
			t.Errorf("README.md Quick start lacks %q", m)
		}
		if m := lacking(readFile(t, ".github/release-notes/v1.3.0.md"), "`agentbell setup`", "desktop notifications", "tray", "desktopNotification.enabled false", "agentbell tray --autostart off", "Nothing changes"); len(m) > 0 {
			t.Errorf(".github/release-notes/v1.3.0.md lacks %q", m)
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

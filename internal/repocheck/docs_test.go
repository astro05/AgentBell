// SPDX-License-Identifier: MIT

package repocheck

import (
	"os"
	"path/filepath"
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
	b, err := os.ReadFile(filepath.Join(repoRoot(t), name))
	if err != nil {
		t.Fatal(err)
	}
	return markdownSections(string(b))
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

	t.Run("SPEC-Distribution-001-AC-39 README shows every install, uninstall and verification command, and the download warnings", func(t *testing.T) {
		const (
			sh  = "https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.sh"
			ps1 = "https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.ps1"
		)
		if m := lacking(readme["Install"],
			"curl -fsSL "+sh+" | sh",
			"irm "+ps1+" | iex",
			"brew install astro05/tap/agentbell",
			"scoop bucket add astro05 https://github.com/astro05/scoop-bucket; scoop install agentbell",
			"winget install astro05.AgentBell",
			"go install github.com/astro05/AgentBell/cmd/agentbell@latest",
		); len(m) > 0 {
			t.Errorf("README.md Install lacks %q", m)
		}
		if m := lacking(readme["Uninstall"],
			"agentbell uninstall --all --purge",
			"curl -fsSL "+sh+` \| sh -s -- --uninstall`,
			"$env:AGENTBELL_UNINSTALL=1; irm "+ps1+` \| iex`,
			"brew uninstall agentbell",
			"scoop uninstall agentbell",
			"winget uninstall astro05.AgentBell",
			`rm "$(go env GOPATH)/bin/agentbell"`,
		); len(m) > 0 {
			t.Errorf("README.md Uninstall lacks %q", m)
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

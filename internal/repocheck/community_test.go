// SPDX-License-Identifier: MIT

package repocheck

import (
	"slices"
	"strings"
	"testing"
)

// The files that let outside developers contribute while maintainers decide what reaches users
// (SPEC-001 D13, G9).
func TestCommunity(t *testing.T) {
	t.Run("SPEC-001-AC-43 CODEOWNERS makes @astro05 the owner of the paths that reach users, and only those", func(t *testing.T) {
		var rules []string
		for _, line := range strings.Split(readFile(t, ".github/CODEOWNERS"), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) != 2 || fields[1] != "@astro05" {
				t.Errorf("CODEOWNERS rule %q; want a path owned by @astro05 only", line)
				continue
			}
			rules = append(rules, fields[0])
		}
		want := []string{"/.github/", "/.goreleaser.yaml", "/install/", "/internal/update/"}
		if slices.Sort(rules); !slices.Equal(rules, want) {
			t.Errorf("CODEOWNERS owns %q; want exactly %q", rules, want)
		}
	})

	t.Run("SPEC-001-AC-44 SECURITY.md says how to report a vulnerability privately and which versions get fixes", func(t *testing.T) {
		security := markdownSections(readFile(t, "SECURITY.md"))
		report, ok := security["Reporting a vulnerability"]
		if !ok {
			t.Error("SECURITY.md has no section Reporting a vulnerability")
		}
		if m := lacking(report, "private vulnerability reporting", "public issue"); len(m) > 0 {
			t.Errorf("SECURITY.md Reporting a vulnerability lacks %q", m)
		}
		if versions, ok := security["Supported versions"]; !ok || !strings.Contains(versions, "latest release") {
			t.Error("SECURITY.md has no section Supported versions naming the latest release")
		}
	})

	t.Run("SPEC-001-AC-45 the pull request and issue templates ask for what a review needs", func(t *testing.T) {
		pr := readFile(t, ".github/pull_request_template.md")
		if m := lacking(pr, "## What and why", "## Linked issue", "## How it was tested",
			"go test ./...", "gofmt", "golangci-lint", "SPDX-License-Identifier: MIT"); len(m) > 0 {
			t.Errorf("pull_request_template.md lacks %q", m)
		}

		frontMatter := func(text string) string {
			if !strings.HasPrefix(text, "---\n") {
				return ""
			}
			end := strings.Index(text[4:], "\n---\n")
			if end < 0 {
				return ""
			}
			return text[4 : 4+end]
		}
		for _, name := range []string{"bug_report.md", "feature_request.md"} {
			text := readFile(t, ".github/ISSUE_TEMPLATE/"+name)
			if m := lacking(frontMatter(text), "name: ", "about: "); len(m) > 0 {
				t.Errorf("%s front matter lacks %q", name, m)
			}
		}
		if m := lacking(readFile(t, ".github/ISSUE_TEMPLATE/bug_report.md"),
			"Operating system", "Agent", "agentbell version", "agentbell doctor --json"); len(m) > 0 {
			t.Errorf("bug_report.md doesn't ask for %q", m)
		}
		if !strings.Contains(readFile(t, ".github/ISSUE_TEMPLATE/config.yml"), "SECURITY.md") {
			t.Error("ISSUE_TEMPLATE/config.yml doesn't link to SECURITY.md")
		}
	})

	t.Run("SPEC-001-AC-46 CONTRIBUTING says how changes get in and how to build from source; README has no pre-release note", func(t *testing.T) {
		text := readFile(t, "CONTRIBUTING.md")
		contributing := markdownSections(text)
		if m := lacking(contributing["How changes get in"], "fork", "pull request", "A maintainer reviews it", "Only maintainers create releases"); len(m) > 0 {
			t.Errorf("CONTRIBUTING.md How changes get in lacks %q", m)
		}
		if m := lacking(contributing["Building from source"], "go install github.com/astro05/AgentBell/cmd/agentbell@latest"); len(m) > 0 {
			t.Errorf("CONTRIBUTING.md Building from source lacks %q", m)
		}
		if !strings.Contains(text, "SECURITY.md") {
			t.Error("CONTRIBUTING.md doesn't link to SECURITY.md")
		}
		for _, line := range strings.Split(readFile(t, "README.md"), "\n") {
			if strings.HasPrefix(line, "> **Status:**") {
				t.Errorf("README.md still has the pre-release note %q", line)
			}
		}
	})
}

// SPDX-License-Identifier: MIT

package repocheck

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// workflow is the part of a GitHub Actions workflow the checks read.
type workflow struct {
	On          map[string]any    `yaml:"on"`
	Permissions map[string]string `yaml:"permissions"`
	Jobs        map[string]job    `yaml:"jobs"`
}

type job struct {
	Needs       any               `yaml:"needs"`
	Permissions map[string]string `yaml:"permissions"`
	Strategy    struct {
		Matrix struct {
			OS []string `yaml:"os"`
		} `yaml:"matrix"`
	} `yaml:"strategy"`
	Steps []step `yaml:"steps"`
}

type step struct {
	Name string            `yaml:"name"`
	Uses string            `yaml:"uses"`
	If   string            `yaml:"if"`
	Run  string            `yaml:"run"`
	With map[string]any    `yaml:"with"`
	Env  map[string]string `yaml:"env"`
}

func readWorkflow(t *testing.T, name string) (workflow, string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), ".github", "workflows", name))
	if err != nil {
		t.Fatal(err)
	}
	var w workflow
	if err := yaml.Unmarshal(b, &w); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return w, string(b)
}

// text is what a step does, for searching: its name, action and script.
func (s step) text() string { return s.Name + "\n" + s.Uses + "\n" + s.Run }

var pinned = regexp.MustCompile(`@[0-9a-f]{40}$`)

func TestReleaseWorkflow(t *testing.T) {
	release, releaseText := readWorkflow(t, "release.yml")
	smoke, smokeText := readWorkflow(t, "release-smoke.yml")

	t.Run("SPEC-Distribution-001-AC-04 release.yml: tags only, checks on 3 OSes first, publishing last, pinned actions, least permissions", func(t *testing.T) {
		if keys := slices.Sorted(maps.Keys(release.On)); !slices.Equal(keys, []string{"push"}) {
			t.Errorf("release.yml runs on %q; want push of tags only", keys)
		}
		push, _ := release.On["push"].(map[string]any)
		if tags, _ := push["tags"].([]any); len(push) != 1 || len(tags) != 1 || tags[0] != "v*" {
			t.Errorf("release.yml push trigger %v; want tags: [v*] only", push)
		}

		checks, release0 := release.Jobs["checks"], release.Jobs["release"]
		if os := slices.Sorted(slices.Values(checks.Strategy.Matrix.OS)); !slices.Equal(os, []string{"macos-latest", "ubuntu-latest", "windows-latest"}) {
			t.Errorf("the checks run on %q; want Windows, macOS and Linux", os)
		}
		var all strings.Builder
		for _, s := range checks.Steps {
			all.WriteString(s.text())
		}
		for _, want := range []string{"gofmt", "go vet", "golangci-lint", "go test"} {
			if !strings.Contains(all.String(), want) {
				t.Errorf("the checks don't run %s", want)
			}
		}
		if release0.Needs != "checks" {
			t.Errorf("the release job needs %v; want checks", release0.Needs)
		}

		// The release job's order: goreleaser without publishing, the size gate, signing,
		// attestation, and only then the publishing steps.
		index := func(match func(step) bool) int {
			return slices.IndexFunc(release0.Steps, match)
		}
		goreleaser := index(func(s step) bool {
			args, _ := s.With["args"].(string)
			return strings.HasPrefix(s.Uses, "goreleaser/goreleaser-action@") && strings.Contains(args, "--skip=publish")
		})
		checksize := index(func(s step) bool { return strings.Contains(s.Run, "go run ./tools/checksize dist") })
		sign := index(func(s step) bool {
			return strings.Contains(s.Run, "cosign sign-blob") && strings.Contains(s.Run, "--bundle dist/checksums.txt.sigstore.json dist/checksums.txt")
		})
		attest := index(func(s step) bool { return strings.HasPrefix(s.Uses, "actions/attest-build-provenance@") })
		publish := index(func(s step) bool { return strings.HasPrefix(s.Name, "publish ") })
		if goreleaser < 0 || checksize < goreleaser || sign < checksize || attest < sign || publish < attest {
			t.Errorf("release steps at %d (goreleaser --skip=publish), %d (checksize), %d (cosign sign-blob), %d (attest), %d (first publish); want them in that order",
				goreleaser, checksize, sign, attest, publish)
		}
		for _, s := range release0.Steps[max(publish, 0):] {
			if !strings.HasPrefix(s.Name, "publish ") {
				t.Errorf("step %q comes after publishing began; publishing must be last", s.Name)
			}
		}
		if !strings.Contains(release0.Steps[max(publish, 0)].Run, "gh release create") {
			t.Errorf("the first publishing step doesn't create the GitHub release")
		}

		for name, w := range map[string]workflow{"release.yml": release, "release-smoke.yml": smoke} {
			for jobName, j := range w.Jobs {
				for _, s := range j.Steps {
					if s.Uses != "" && !pinned.MatchString(s.Uses) {
						t.Errorf("%s, job %s: %s is not pinned by a 40-character commit SHA", name, jobName, s.Uses)
					}
				}
			}
			if len(w.Permissions) != 0 {
				t.Errorf("%s grants %v to every job; want permissions: {} at the top", name, w.Permissions)
			}
		}
		allowed := map[string]map[string]string{
			"checks":  {"contents": "read"},
			"release": {"contents": "write", "id-token": "write", "attestations": "write"},
		}
		for name, j := range release.Jobs {
			if !maps.Equal(j.Permissions, allowed[name]) {
				t.Errorf("release.yml job %s has permissions %v; want %v", name, j.Permissions, allowed[name])
			}
		}
		for name, j := range smoke.Jobs {
			for scope, level := range j.Permissions {
				if level != "read" {
					t.Errorf("release-smoke.yml job %s may %s %s; it only reads", name, level, scope)
				}
			}
		}
	})

	t.Run("SPEC-Distribution-001-AC-26 the channels are published with TAP_GITHUB_TOKEN, and no other secret is used", func(t *testing.T) {
		secrets := regexp.MustCompile(`secrets\.([A-Za-z0-9_]+)`)
		var used []string
		for _, m := range secrets.FindAllStringSubmatch(releaseText, -1) {
			used = append(used, m[1])
		}
		if slices.Sort(used); !slices.Equal(slices.Compact(used), []string{"TAP_GITHUB_TOKEN"}) {
			t.Errorf("release.yml uses the secrets %q; want TAP_GITHUB_TOKEN only", used)
		}
		if m := secrets.FindAllString(smokeText, -1); len(m) > 0 {
			t.Errorf("release-smoke.yml uses %q; want no secret", m)
		}
		channels := map[string]bool{}
		for _, s := range release.Jobs["release"].Steps {
			for _, channel := range []string{"formula", "scoop", "winget"} {
				if strings.Contains(s.Run, "sh packaging/publish.sh "+channel+" ") {
					channels[channel] = true
					if s.Env["GH_TOKEN"] != "${{ secrets.TAP_GITHUB_TOKEN }}" {
						t.Errorf("step %q publishes with GH_TOKEN %q; want TAP_GITHUB_TOKEN", s.Name, s.Env["GH_TOKEN"])
					}
				}
			}
		}
		if len(channels) != 3 {
			t.Errorf("release.yml publishes %v; want formula, scoop and winget", channels)
		}

		script, err := os.ReadFile(filepath.Join(repoRoot(t), "packaging", "publish.sh"))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			`tap="astro05/homebrew-tap"`,
			`put_file "$tap" Formula/agentbell.rb`,
			`bucket="astro05/scoop-bucket"`,
			`put_file "$bucket" bucket/agentbell.json`,
			`fork="astro05/winget-pkgs"`,
			`upstream="microsoft/winget-pkgs"`,
			`gh pr create --repo "$upstream" --base master --head "astro05:$branch"`,
		} {
			if !strings.Contains(string(script), want) {
				t.Errorf("packaging/publish.sh lacks %s", want)
			}
		}
	})
}

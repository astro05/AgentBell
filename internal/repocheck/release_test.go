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
	Environment any               `yaml:"environment"`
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

func readWorkflow(t *testing.T, name string) workflow {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), ".github", "workflows", name))
	if err != nil {
		t.Fatal(err)
	}
	var w workflow
	if err := yaml.Unmarshal(b, &w); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return w
}

// text is what a step does, for searching: its name, action and script.
func (s step) text() string { return s.Name + "\n" + s.Uses + "\n" + s.Run }

var pinned = regexp.MustCompile(`@[0-9a-f]{40}$`)

func TestReleaseWorkflow(t *testing.T) {
	release := readWorkflow(t, "release.yml")
	smoke := readWorkflow(t, "release-smoke.yml")
	smokeARM := readWorkflow(t, "release-smoke-arm64.yml")

	t.Run("SPEC-Distribution-001-AC-04 release.yml: tags only, checks on 3 OSes first, publishing last, pinned actions, least permissions", func(t *testing.T) {
		if keys := slices.Sorted(maps.Keys(release.On)); !slices.Equal(keys, []string{"push"}) {
			t.Errorf("release.yml runs on %q; want push of tags only", keys)
		}
		push, _ := release.On["push"].(map[string]any)
		if tags, _ := push["tags"].([]any); len(push) != 1 || len(tags) != 1 || tags[0] != "v*" {
			t.Errorf("release.yml push trigger %v; want tags: [v*] only", push)
		}

		checks, release0 := release.Jobs["checks"], release.Jobs["release"]
		if os := slices.Sorted(slices.Values(checks.Strategy.Matrix.OS)); !slices.Equal(os, []string{"macos-15-intel", "ubuntu-latest", "windows-latest"}) {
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

		for name, w := range map[string]workflow{"release.yml": release, "release-smoke.yml": smoke, "release-smoke-arm64.yml": smokeARM} {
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
		for file, w := range map[string]workflow{"release-smoke.yml": smoke, "release-smoke-arm64.yml": smokeARM} {
			for name, j := range w.Jobs {
				for scope, level := range j.Permissions {
					if level != "read" {
						t.Errorf("%s job %s may %s %s; it only reads", file, name, level, scope)
					}
				}
			}
		}
	})

	t.Run("SPEC-Distribution-001-AC-46 GoReleaser builds the version of the pushed tag, not another tag on the same commit", func(t *testing.T) {
		steps := release.Jobs["release"].Steps
		i := slices.IndexFunc(steps, func(s step) bool { return strings.HasPrefix(s.Uses, "goreleaser/goreleaser-action@") })
		if i < 0 {
			t.Fatal("release.yml's release job has no goreleaser step")
		}
		if got := steps[i].Env["GORELEASER_CURRENT_TAG"]; got != "${{ github.ref_name }}" {
			t.Errorf("the goreleaser step's GORELEASER_CURRENT_TAG is %q; want ${{ github.ref_name }}", got)
		}
	})

	t.Run("SPEC-Distribution-001-AC-26 no secret, publishing in the environment release, and no package channel", func(t *testing.T) {
		root := repoRoot(t)
		workflows, err := filepath.Glob(filepath.Join(root, ".github", "workflows", "*.yml"))
		if err != nil || len(workflows) == 0 {
			t.Fatalf("no workflows found (%v)", err)
		}
		for _, path := range workflows {
			if strings.Contains(readFile(t, ".github/workflows/"+filepath.Base(path)), "secrets.") {
				t.Errorf("%s references a secret; a release uses none (INV-09)", filepath.Base(path))
			}
		}

		publishing := 0
		for name, j := range release.Jobs {
			for _, s := range j.Steps {
				if strings.Contains(s.Run, "gh release create") {
					publishing++
					// environment: release, or its long form environment: {name: release}.
					env, _ := j.Environment.(string)
					if long, ok := j.Environment.(map[string]any); ok {
						env, _ = long["name"].(string)
					}
					if env != "release" {
						t.Errorf("job %s publishes the GitHub release in environment %v; want release", name, j.Environment)
					}
				}
			}
		}
		if publishing != 1 {
			t.Errorf("%d steps publish the GitHub release; want one", publishing)
		}

		for _, gone := range []string{"packaging/publish.sh", "packaging/homebrew", "tools/formula"} {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(gone))); err == nil {
				t.Errorf("%s still exists", gone)
			}
		}

		// packaging/ is gone (checked above); tools/ holds the release's own programs.
		searched := append([]string{filepath.Join(root, ".goreleaser.yaml")}, workflows...)
		err = filepath.WalkDir(filepath.Join(root, "tools"), func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				searched = append(searched, path)
			}
			return err
		})
		if err != nil {
			t.Fatalf("walking tools/: %v", err)
		}
		for _, path := range searched {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				t.Fatal(err)
			}
			text := readFile(t, filepath.ToSlash(rel))
			for _, name := range []string{"homebrew-tap", "scoop-bucket", "winget-pkgs"} {
				if strings.Contains(text, name) {
					t.Errorf("%s names %s", filepath.ToSlash(rel), name)
				}
			}
		}
	})
}

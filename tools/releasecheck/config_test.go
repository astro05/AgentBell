// SPDX-License-Identifier: MIT

package releasecheck

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// goreleaser is the part of .goreleaser.yaml the checks read.
type goreleaser struct {
	Builds []struct {
		ID           string   `yaml:"id"`
		Main         string   `yaml:"main"`
		Binary       string   `yaml:"binary"`
		Env          []string `yaml:"env"`
		GOOS         []string `yaml:"goos"`
		GOARCH       []string `yaml:"goarch"`
		Flags        []string `yaml:"flags"`
		Ldflags      []string `yaml:"ldflags"`
		ModTimestamp string   `yaml:"mod_timestamp"`
	} `yaml:"builds"`
	Archives []struct {
		NameTemplate    string   `yaml:"name_template"`
		Formats         []string `yaml:"formats"`
		FormatOverrides []struct {
			GOOS    string   `yaml:"goos"`
			Formats []string `yaml:"formats"`
		} `yaml:"format_overrides"`
		Files []struct {
			Src string `yaml:"src"`
		} `yaml:"files"`
	} `yaml:"archives"`
	Changelog struct {
		Use    string `yaml:"use"`
		Groups []struct {
			Title  string `yaml:"title"`
			Regexp string `yaml:"regexp"`
		} `yaml:"groups"`
		Filters struct {
			Exclude []string `yaml:"exclude"`
		} `yaml:"filters"`
	} `yaml:"changelog"`
	Release struct {
		Prerelease string `yaml:"prerelease"`
	} `yaml:"release"`
	Scoops []struct {
		SkipUpload string `yaml:"skip_upload"`
	} `yaml:"scoops"`
	Winget []struct {
		SkipUpload string `yaml:"skip_upload"`
	} `yaml:"winget"`
}

// workflow is the part of a GitHub Actions workflow the checks read.
type workflow struct {
	Jobs map[string]struct {
		Steps []struct {
			Name string `yaml:"name"`
			If   string `yaml:"if"`
			Run  string `yaml:"run"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

func readYAML(t *testing.T, rel string, v any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", rel))
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(b, v); err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
}

func TestConfig(t *testing.T) {
	var g goreleaser
	readYAML(t, ".goreleaser.yaml", &g)

	t.Run("SPEC-Distribution-001-AC-05 a pre-release tag makes a pre-release and skips the package channels", func(t *testing.T) {
		if g.Release.Prerelease != "auto" {
			t.Errorf("release.prerelease = %q; want auto", g.Release.Prerelease)
		}
		if len(g.Scoops) != 1 || g.Scoops[0].SkipUpload != "auto" || len(g.Winget) != 1 || g.Winget[0].SkipUpload != "auto" {
			t.Errorf("scoops %+v, winget %+v; want one each with skip_upload: auto", g.Scoops, g.Winget)
		}
		var w workflow
		readYAML(t, ".github/workflows/release.yml", &w)
		channels := map[string]bool{}
		for _, step := range w.Jobs["release"].Steps {
			for _, channel := range []string{"Homebrew", "Scoop", "WinGet"} {
				if strings.HasPrefix(step.Name, "publish the "+channel) {
					channels[channel] = true
					if strings.ReplaceAll(step.If, " ", "") != "${{!contains(github.ref_name,'-')}}" {
						t.Errorf("step %q runs if %q; want it skipped for tags with a -", step.Name, step.If)
					}
				}
			}
			if step.Name == "publish the GitHub release" && !strings.Contains(step.Run, "*-*) set -- \"$@\" --prerelease") {
				t.Errorf("the GitHub release step doesn't make a pre-release for tags with a -:\n%s", step.Run)
			}
		}
		if len(channels) != 3 {
			t.Errorf("release.yml publishes to %v; want Homebrew, Scoop and WinGet", channels)
		}
	})

	t.Run("SPEC-Distribution-001-AC-06 the build flags, archive names and release notes are as D1 and D3 say", func(t *testing.T) {
		if len(g.Builds) != 1 {
			t.Fatalf("%d builds; want one", len(g.Builds))
		}
		b := g.Builds[0]
		const ldflags = "-s -w -X main.version={{.Version}} -X main.commit={{.ShortCommit}} -X main.date={{.CommitDate}}"
		if b.Main != "./cmd/agentbell" || b.Binary != "agentbell" || !slices.Equal(b.Env, []string{"CGO_ENABLED=0"}) ||
			!slices.Equal(b.Flags, []string{"-trimpath"}) || !slices.Equal(b.Ldflags, []string{ldflags}) ||
			b.ModTimestamp != "{{ .CommitTimestamp }}" ||
			!slices.Equal(b.GOOS, []string{"linux", "darwin", "windows"}) || !slices.Equal(b.GOARCH, []string{"amd64", "arm64"}) {
			t.Errorf("build %+v; want D3", b)
		}

		if len(g.Archives) != 1 {
			t.Fatalf("%d archives; want one", len(g.Archives))
		}
		a := g.Archives[0]
		var files []string
		for _, f := range a.Files {
			files = append(files, f.Src)
		}
		if a.NameTemplate != "agentbell_{{ .Os }}_{{ .Arch }}" || !slices.Equal(a.Formats, []string{"tar.gz"}) ||
			len(a.FormatOverrides) != 1 || a.FormatOverrides[0].GOOS != "windows" || !slices.Equal(a.FormatOverrides[0].Formats, []string{"zip"}) ||
			!slices.Equal(files, []string{"LICENSE", "README.md", "THIRD_PARTY_NOTICES.txt"}) {
			t.Errorf("archive %+v; want D1's names, tar.gz (zip on Windows), and LICENSE, README.md, THIRD_PARTY_NOTICES.txt", a)
		}

		c := g.Changelog
		if c.Use != "git" {
			t.Errorf("changelog.use = %q; want git", c.Use)
		}
		grouped := func(message string) bool {
			for _, group := range c.Groups {
				if group.Regexp != "" && regexp.MustCompile(group.Regexp).MatchString(message) {
					return true
				}
			}
			return false
		}
		excluded := func(message string) bool {
			for _, pattern := range c.Filters.Exclude {
				if regexp.MustCompile(pattern).MatchString(message) {
					return true
				}
			}
			return false
		}
		for _, kind := range []string{"feat", "fix"} {
			for _, message := range []string{"0123abc " + kind + ": a", kind + "(setup): b", kind + "!: c"} {
				if !grouped(message) || excluded(message) {
					t.Errorf("%q: grouped %v, excluded %v; want it in a group", message, grouped(message), excluded(message))
				}
			}
		}
		for _, kind := range []string{"docs", "chore", "test", "ci", "style"} {
			for _, message := range []string{"0123abc " + kind + ": a", kind + "(specs): b"} {
				if !excluded(message) {
					t.Errorf("%q is not left out of the release notes", message)
				}
			}
		}
	})
}

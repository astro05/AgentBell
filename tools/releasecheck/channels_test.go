// SPDX-License-Identifier: MIT

package releasecheck

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

func TestChannels(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-24 the Scoop manifest installs both Windows builds and updates itself", func(t *testing.T) {
		dir := dist(t)
		meta := readMetadata(t, dir)
		sums, _ := checksums(t, dir)
		var m struct {
			Version      string `json:"version"`
			License      string `json:"license"`
			Architecture map[string]struct {
				URL  string   `json:"url"`
				Bin  []string `json:"bin"`
				Hash string   `json:"hash"`
			} `json:"architecture"`
			Checkver   string `json:"checkver"`
			Autoupdate struct {
				Architecture map[string]struct {
					URL string `json:"url"`
				} `json:"architecture"`
				Hash struct {
					URL string `json:"url"`
				} `json:"hash"`
			} `json:"autoupdate"`
		}
		b, err := os.ReadFile(filepath.Join(dir, "scoop", "bucket", "agentbell.json"))
		if err == nil {
			err = json.Unmarshal(b, &m)
		}
		if err != nil {
			t.Fatalf("the Scoop manifest: %v", err)
		}
		if m.Version != meta.Version || m.License != "MIT" || m.Checkver != "github" {
			t.Errorf("version %q, license %q, checkver %q; want %s, MIT, github", m.Version, m.License, m.Checkver, meta.Version)
		}
		for arch, target := range map[string]string{"64bit": "windows_amd64", "arm64": "windows_arm64"} {
			a, asset := m.Architecture[arch], archiveName(target)
			if !strings.HasSuffix(a.URL, "/"+asset) || a.Hash != sums[asset] || !slices.Equal(a.Bin, []string{"agentbell.exe"}) {
				t.Errorf("architecture %s: %+v; want %s with SHA-256 %s and bin agentbell.exe", arch, a, asset, sums[asset])
			}
			if u := m.Autoupdate.Architecture[arch].URL; !strings.Contains(u, "$version") || !strings.HasSuffix(u, "/"+asset) {
				t.Errorf("autoupdate %s URL %q; want a template with $version ending in %s", arch, u, asset)
			}
		}
		if !strings.HasSuffix(m.Autoupdate.Hash.URL, "checksums.txt") {
			t.Errorf("autoupdate hash URL %q; want the release's checksums.txt", m.Autoupdate.Hash.URL)
		}
	})

	t.Run("SPEC-Distribution-001-AC-25 the WinGet manifests install a portable agentbell.exe for both architectures", func(t *testing.T) {
		dir := dist(t)
		meta := readMetadata(t, dir)
		sums, _ := checksums(t, dir)
		folder := filepath.Join(dir, "winget", "manifests", "a", "astro05", "AgentBell", meta.Version)
		read := func(name string, v any) {
			t.Helper()
			b, err := os.ReadFile(filepath.Join(folder, name))
			if err == nil {
				err = yaml.Unmarshal(b, v)
			}
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		var version struct {
			PackageIdentifier string `yaml:"PackageIdentifier"`
			PackageVersion    string `yaml:"PackageVersion"`
			ManifestType      string `yaml:"ManifestType"`
		}
		read("astro05.AgentBell.yaml", &version)
		if version.PackageIdentifier != "astro05.AgentBell" || version.PackageVersion != meta.Version || version.ManifestType != "version" {
			t.Errorf("version manifest %+v", version)
		}
		var locale struct {
			PackageIdentifier string `yaml:"PackageIdentifier"`
			Publisher         string `yaml:"Publisher"`
			License           string `yaml:"License"`
			ManifestType      string `yaml:"ManifestType"`
		}
		read("astro05.AgentBell.locale.en-US.yaml", &locale)
		if locale.PackageIdentifier != "astro05.AgentBell" || locale.Publisher != "astro05" || locale.License != "MIT" || locale.ManifestType != "defaultLocale" {
			t.Errorf("default-locale manifest %+v; want astro05.AgentBell, publisher astro05, licence MIT", locale)
		}
		var installer struct {
			PackageIdentifier string `yaml:"PackageIdentifier"`
			InstallerType     string `yaml:"InstallerType"`
			Installers        []struct {
				Architecture         string `yaml:"Architecture"`
				NestedInstallerType  string `yaml:"NestedInstallerType"`
				NestedInstallerFiles []struct {
					RelativeFilePath     string `yaml:"RelativeFilePath"`
					PortableCommandAlias string `yaml:"PortableCommandAlias"`
				} `yaml:"NestedInstallerFiles"`
				InstallerURL    string `yaml:"InstallerUrl"`
				InstallerSha256 string `yaml:"InstallerSha256"`
			} `yaml:"Installers"`
		}
		read("astro05.AgentBell.installer.yaml", &installer)
		if installer.PackageIdentifier != "astro05.AgentBell" || installer.InstallerType != "zip" {
			t.Errorf("installer manifest: %q, InstallerType %q; want astro05.AgentBell, zip", installer.PackageIdentifier, installer.InstallerType)
		}
		seen := map[string]bool{}
		for _, in := range installer.Installers {
			asset := map[string]string{"x64": "agentbell_windows_amd64.zip", "arm64": "agentbell_windows_arm64.zip"}[in.Architecture]
			seen[in.Architecture] = true
			if asset == "" || in.NestedInstallerType != "portable" || len(in.NestedInstallerFiles) != 1 ||
				in.NestedInstallerFiles[0].RelativeFilePath != "agentbell.exe" || in.NestedInstallerFiles[0].PortableCommandAlias != "agentbell" ||
				!strings.HasSuffix(in.InstallerURL, "/"+asset) || strings.ToLower(in.InstallerSha256) != sums[asset] {
				t.Errorf("installer %+v; want a portable agentbell.exe, alias agentbell, from %s with SHA-256 %s", in, asset, sums[asset])
			}
		}
		if !seen["x64"] || !seen["arm64"] || len(seen) != 2 {
			t.Errorf("installers for %v; want x64 and arm64", seen)
		}
	})
}

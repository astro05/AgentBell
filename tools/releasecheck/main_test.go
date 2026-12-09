// SPDX-License-Identifier: MIT

package releasecheck

import (
	"crypto/sha256"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// sizeLimit is SPEC-001 INV-08's 10 MiB per binary.
const sizeLimit = 10 << 20

func TestArchives(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-01 six archives of four files each, one checksum line per archive, an SPDX SBOM per archive", func(t *testing.T) {
		dir := dist(t)
		var want []string
		for _, target := range targets {
			want = append(want, archiveName(target))
		}
		slices.Sort(want)
		var got []string
		for _, pattern := range []string{"agentbell_*.tar.gz", "agentbell_*.zip"} {
			matches, _ := filepath.Glob(filepath.Join(dir, pattern))
			for _, m := range matches {
				got = append(got, filepath.Base(m))
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("archives %q; want %q", got, want)
		}

		sums, order := checksums(t, dir)
		if slices.Sort(order); !slices.Equal(order, want) {
			t.Errorf("checksums.txt lists %q; want exactly the archives %q", order, want)
		}
		for _, target := range targets {
			name := archiveName(target)
			path := filepath.Join(dir, name)
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != sums[name] {
				t.Errorf("%s: SHA-256 %x; checksums.txt says %s", name, sum, sums[name])
			}
			files := slices.Sorted(maps.Keys(archiveFiles(t, path)))
			wantFiles := []string{"LICENSE", "README.md", "THIRD_PARTY_NOTICES.txt", binaryName(target)}
			slices.Sort(wantFiles)
			if !slices.Equal(files, wantFiles) {
				t.Errorf("%s holds %q; want %q at its root", name, files, wantFiles)
			}

			var sbom struct {
				SPDXVersion string `json:"spdxVersion"`
				Name        string `json:"name"`
				Packages    []any  `json:"packages"`
			}
			b, err = os.ReadFile(filepath.Join(dir, name+".sbom.json"))
			if err == nil {
				err = json.Unmarshal(b, &sbom)
			}
			if err != nil || !strings.HasPrefix(sbom.SPDXVersion, "SPDX-") || sbom.Name != name || len(sbom.Packages) == 0 {
				t.Errorf("%s.sbom.json: %v, spdxVersion %q, name %q, %d packages; want an SPDX JSON SBOM of %s", name, err, sbom.SPDXVersion, sbom.Name, len(sbom.Packages), name)
			}
		}
	})
}

func TestBinaries(t *testing.T) {
	t.Run("SPEC-Distribution-001-AC-02 every binary is cgo-free, trimmed, stripped, stamped and at most 10 MiB", func(t *testing.T) {
		dir := dist(t)
		meta := readMetadata(t, dir)
		for target, binary := range binaries(t, dir) {
			settings, _ := buildInfo(t, binary)
			if settings["CGO_ENABLED"] != "0" || settings["-trimpath"] != "true" {
				t.Errorf("%s: CGO_ENABLED=%q, -trimpath=%q; want 0 and true", target, settings["CGO_ENABLED"], settings["-trimpath"])
			}
			if why := symbols(binary); why != "" {
				t.Errorf("%s: %s; want no symbol table (-s)", target, why)
			}
			if info, err := os.Stat(binary); err != nil || info.Size() > sizeLimit {
				t.Errorf("%s: %v bytes (%v); want at most %d", target, info.Size(), err, sizeLimit)
			}
		}

		if runtime.GOOS+"_"+runtime.GOARCH != "linux_amd64" {
			t.Logf("the linux/amd64 binary runs only on linux/amd64; this is %s/%s", runtime.GOOS, runtime.GOARCH)
			return
		}
		home := t.TempDir()
		cmd := exec.Command(binaries(t, dir)["linux_amd64"], "version", "--json")
		cmd.Env = []string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "XDG_STATE_HOME=" + home, "XDG_CACHE_HOME=" + home, "PATH=/usr/bin:/bin"}
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("version --json: %v", err)
		}
		var v struct{ Version, Commit, Date string }
		if err := json.Unmarshal(out, &v); err != nil {
			t.Fatalf("version --json: %v: %s", err, out)
		}
		if _, err := time.Parse(time.RFC3339, v.Date); err != nil || v.Version != meta.Version || len(v.Commit) < 7 || !strings.HasPrefix(meta.Commit, v.Commit) {
			t.Errorf("version --json %s; want version %s, a short commit of %s and an RFC 3339 date", out, meta.Version, meta.Commit)
		}
	})
}

// symbols says what symbol table a binary still has, "" when it has none: ELF and PE have
// none at all after -s; Mach-O keeps the dynamic loader's few, but no Go symbols.
func symbols(path string) string {
	if f, err := elf.Open(path); err == nil {
		defer func() { _ = f.Close() }()
		if syms, err := f.Symbols(); !errors.Is(err, elf.ErrNoSymbols) {
			return "ELF symbol table with " + strconv.Itoa(len(syms)) + " symbols"
		}
		return ""
	}
	if f, err := pe.Open(path); err == nil {
		defer func() { _ = f.Close() }()
		if len(f.Symbols) > 0 {
			return "PE symbol table with " + strconv.Itoa(len(f.Symbols)) + " symbols"
		}
		return ""
	}
	f, err := macho.Open(path)
	if err != nil {
		return "not an ELF, PE or Mach-O file: " + err.Error()
	}
	defer func() { _ = f.Close() }()
	if f.Symtab != nil {
		for _, s := range f.Symtab.Syms {
			if s.Name == "main.main" || s.Name == "_main.main" {
				return "Mach-O symbol table with Go symbols"
			}
		}
	}
	return ""
}

// SPDX-License-Identifier: MIT

// Command formula prints the Homebrew formula of a release (SPEC-Distribution-001 D6): the
// template packaging/homebrew/agentbell.rb.tmpl filled with the version and the SHA-256 of each
// macOS and Linux archive, read from the release's checksums.txt. release.yml pushes its output
// to astro05/homebrew-tap as Formula/agentbell.rb.
//
//	go run ./tools/formula -version 1.2.3 -checksums dist/checksums.txt [-template packaging/homebrew/agentbell.rb.tmpl]
package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"text/template"
)

// download is where a release's assets are (D1).
const download = "https://github.com/astro05/AgentBell/releases/download"

// targets are the archives a formula installs, by os_arch.
var targets = []string{"darwin_arm64", "darwin_amd64", "linux_arm64", "linux_amd64"}

var semver = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)

func main() {
	version := flag.String("version", "", "the release version, without the v: 1.2.3")
	checksums := flag.String("checksums", "dist/checksums.txt", "the release's checksums.txt")
	tmpl := flag.String("template", "packaging/homebrew/agentbell.rb.tmpl", "the formula template")
	flag.Parse()
	if err := run(*version, *checksums, *tmpl, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "formula:", err)
		os.Exit(1)
	}
}

// formula is what the template sees.
type formula struct {
	Version string
	sums    map[string]string
}

// URL is the download URL of the archive of target (os_arch).
func (f formula) URL(target string) string {
	return fmt.Sprintf("%s/v%s/agentbell_%s.tar.gz", download, f.Version, target)
}

// SHA256 is the checksum of the archive of target.
func (f formula) SHA256(target string) string {
	return f.sums["agentbell_"+target+".tar.gz"]
}

func run(version, checksums, tmpl string, w io.Writer) error {
	version = strings.TrimPrefix(version, "v")
	if !semver.MatchString(version) {
		return fmt.Errorf("-version %q is not a version like 1.2.3", version)
	}
	sums, err := readChecksums(checksums)
	if err != nil {
		return err
	}
	var missing []string
	for _, target := range targets {
		if sums["agentbell_"+target+".tar.gz"] == "" {
			missing = append(missing, "agentbell_"+target+".tar.gz")
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s has no SHA-256 for %s", checksums, strings.Join(missing, ", "))
	}
	text, err := os.ReadFile(tmpl)
	if err != nil {
		return err
	}
	t, err := template.New("formula").Option("missingkey=error").Parse(string(text))
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := t.Execute(&out, formula{Version: version, sums: sums}); err != nil {
		return err
	}
	_, err = w.Write(out.Bytes())
	return err
}

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// readChecksums reads lines of "<sha256 hex>  <file>".
func readChecksums(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	sums := map[string]string{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		fields := strings.Fields(s.Text())
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 2 || !sha256Hex.MatchString(strings.ToLower(fields[0])) {
			return nil, fmt.Errorf("%s: not a checksum line: %q", path, s.Text())
		}
		sums[strings.TrimPrefix(fields[1], "*")] = strings.ToLower(fields[0])
	}
	if err := s.Err(); err != nil {
		return nil, err
	}
	if len(sums) == 0 {
		return nil, errors.New(path + " is empty")
	}
	return sums, nil
}

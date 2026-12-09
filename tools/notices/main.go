// SPDX-License-Identifier: MIT

// Command notices writes THIRD_PARTY_NOTICES.txt for the release archives (SPEC-Distribution-001
// D13): the licence of every module linked into agentbell on any release platform, as go-licenses
// finds it, and Go's own. It first runs `go-licenses check` with the allowed licences, so a
// release that would ship any other licence fails. GoReleaser runs it before building.
//
//	go run ./tools/notices [-dir .] [-pkg ./cmd/agentbell] [-out THIRD_PARTY_NOTICES.txt]
//
// With -out "", it only checks. It needs go-licenses v2 on PATH.
package main

import (
	"bytes"
	"cmp"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// allowed are the licences a release may ship (DEC-001: no copyleft in an archive).
var allowed = []string{"MIT", "BSD-2-Clause", "BSD-3-Clause", "Apache-2.0", "ISC", "Unlicense"}

// platforms are the release targets' operating systems; each links a different set of modules.
var platforms = []string{"linux", "darwin", "windows"}

// marker starts each record of the report template; it can't occur in a licence text's first line.
const marker = "\x1eNOTICE\t"

const reportTemplate = "{{ range . }}" + marker + "{{ .Name }}\t{{ .Version }}\t{{ .LicenseName }}\n{{ .LicenseText }}\n{{ end }}"

func main() {
	dir := flag.String("dir", ".", "the module to check")
	pkg := flag.String("pkg", "./cmd/agentbell", "the package whose dependencies are checked, relative to -dir")
	out := flag.String("out", "THIRD_PARTY_NOTICES.txt", `the notices file, relative to -dir; "" only checks`)
	flag.Parse()
	if err := run(*dir, *pkg, *out, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "notices:", err)
		os.Exit(1)
	}
}

// module is one third-party module and its licence.
type module struct {
	name, version string
	licences      []string
	text          string
}

func run(dir, pkg, out string, stderr io.Writer) error {
	if _, err := exec.LookPath("go-licenses"); err != nil {
		return fmt.Errorf("go-licenses is not on PATH; install it with: go install github.com/google/go-licenses/v2@v2.0.1 (%w)", err)
	}
	self, err := goOutput(dir, nil, "list", "-m")
	if err != nil {
		return err
	}
	self = strings.TrimSpace(self)
	template, err := os.CreateTemp("", "notices-*.tpl")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(template.Name()) }()
	if _, err := template.WriteString(reportTemplate); err != nil {
		return err
	}
	if err := template.Close(); err != nil {
		return err
	}

	found := map[string]*module{}
	for _, goos := range platforms {
		env := []string{"GOOS=" + goos, "GOARCH=amd64", "CGO_ENABLED=0"}
		if _, err := goLicenses(dir, env, "check", pkg, "--ignore", self, "--allowed_licenses", strings.Join(allowed, ",")); err != nil {
			return fmt.Errorf("a %s build would ship a licence outside %s:\n%w", goos, strings.Join(allowed, ", "), err)
		}
		if out == "" {
			continue
		}
		report, err := goLicenses(dir, env, "report", pkg, "--ignore", self, "--template", template.Name())
		if err != nil {
			return fmt.Errorf("the %s report: %w", goos, err)
		}
		for _, m := range parse(report) {
			if have, ok := found[m.name]; ok {
				have.licences = union(have.licences, m.licences)
				continue
			}
			found[m.name] = &m
		}
	}
	if out == "" {
		return nil
	}
	goRoot, err := goOutput(dir, nil, "env", "GOROOT")
	if err != nil {
		return err
	}
	goLicence, err := os.ReadFile(filepath.Join(strings.TrimSpace(goRoot), "LICENSE"))
	if err != nil {
		return err
	}
	modules := make([]module, 0, len(found))
	for _, m := range found {
		modules = append(modules, *m)
	}
	slices.SortFunc(modules, func(a, b module) int { return cmp.Compare(a.name, b.name) })
	goVersion, err := goOutput(dir, nil, "env", "GOVERSION")
	if err != nil {
		return err
	}
	notices := render(modules, module{name: "Go (standard library and runtime)", version: strings.TrimSpace(goVersion), licences: []string{"BSD-3-Clause"}, text: string(goLicence)})
	_, _ = fmt.Fprintf(stderr, "notices: %d modules written to %s\n", len(modules)+1, out)
	return os.WriteFile(filepath.Join(dir, out), []byte(notices), 0o644)
}

// parse reads the records the report template printed.
func parse(report string) []module {
	var modules []module
	for _, record := range strings.Split(report, marker)[1:] {
		head, text, _ := strings.Cut(record, "\n")
		fields := strings.Split(head, "\t")
		if len(fields) != 3 {
			continue
		}
		modules = append(modules, module{name: fields[0], version: fields[1], licences: []string{fields[2]}, text: strings.TrimSpace(text)})
	}
	return modules
}

func union(a, b []string) []string {
	out := slices.Clone(a)
	for _, s := range b {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

const rule = "================================================================================"

// render is the notices file: Go first, then the modules by name, each with its licence text.
func render(modules []module, golang module) string {
	var b strings.Builder
	b.WriteString("Third-party notices for AgentBell\n\n")
	b.WriteString("AgentBell is licensed under the MIT License (see LICENSE). Its release binaries include\n")
	b.WriteString("the software below, each under its own licence, reproduced here as its authors require.\n")
	for _, m := range append([]module{golang}, modules...) {
		fmt.Fprintf(&b, "\n%s\n%s %s\nLicence: %s\n%s\n\n%s\n", rule, m.name, m.version, strings.Join(m.licences, ", "), rule, strings.TrimSpace(strings.ReplaceAll(m.text, "\r\n", "\n")))
	}
	return b.String()
}

func goOutput(dir string, env []string, args ...string) (string, error) {
	return command(dir, env, "go", args...)
}

func goLicenses(dir string, env []string, args ...string) (string, error) {
	return command(dir, env, "go-licenses", args...)
}

func command(dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

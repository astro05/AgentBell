// SPDX-License-Identifier: MIT

package update

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/astro05/AgentBell/internal/cli"
	"github.com/astro05/AgentBell/internal/cli/ui"
	"github.com/astro05/AgentBell/internal/platform"
)

// The codes of `update` (SPEC-Distribution-001 §4.2).
const (
	codeManaged      = "E_MANAGED_INSTALL"
	codeNetwork      = "E_NETWORK"
	codeNotFound     = "E_RELEASE_NOT_FOUND"
	codeChecksum     = "E_CHECKSUM"
	codeArchive      = "E_ARCHIVE"
	codeVerify       = "E_VERIFY"
	codeSwap         = "E_SWAP"
	codePermission   = "E_PERMISSION"
	exitFailure      = 1
	defaultBase      = "https://github.com/astro05/AgentBell/releases"
	baseVar          = "AGENTBELL_DOWNLOAD_BASE"
	maxDownload      = 30 << 20 // bytes of an archive, and of the binary in it
	maxChecksums     = 1 << 20
	connectWait      = 10 * time.Second // connect, TLS and headers (§2.3)
	downloadWait     = 60 * time.Second // the whole of one download
	defaultVerifyFor = 5 * time.Second  // `<exe>.new version --json`
)

// Deps are the parts of `update` that tests replace; the zero value is the real thing.
type Deps struct {
	Get        Get                                 // nil: the OS's HTTP client, proxies from the environment, the timeouts of §2.3
	Executable func() (string, error)              // nil: os.Executable with links resolved
	GOOS       string                              // "": runtime.GOOS
	GOARCH     string                              // "": runtime.GOARCH
	Home       func() (string, error)              // nil: os.UserHomeDir
	Rename     func(oldpath, newpath string) error // nil: os.Rename
	VerifyFor  time.Duration                       // 0: 5 s
	// TrayRunning reports whether a Tray runs (SPEC-Tray-001 Running), and RestartTray stops it
	// and starts the one of exe (D17); nil: no Tray to restart.
	TrayRunning func(env cli.Env) bool
	RestartTray func(ctx context.Context, env cli.Env, exe string) error
}

// options are the flags of `update`.
type options struct {
	check, yes, asJSON, pause bool
	version                   string
}

// report is the `update --json` document; the field order is the contract (§3.2).
type report struct {
	SchemaVersion int    `json:"schemaVersion"`
	Method        Method `json:"method"`
	Current       string `json:"current"`
	Latest        string `json:"latest"`
	Result        string `json:"result"` // "up-to-date", "available", "updated" or "refused"
	Command       string `json:"command"`
	// TrayRestarted is there once the program is updated: whether a running Tray was started
	// again from it (D17).
	TrayRestarted *bool `json:"trayRestarted,omitempty"`
}

// tagPattern is a release tag: vMAJOR.MINOR.PATCH, maybe with a pre-release part.
var tagPattern = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)(-[0-9A-Za-z.-]+)?$`)

// Command returns `agentbell update`.
func Command(d Deps) cli.Command {
	var o options
	return cli.Command{
		Name:    "update",
		Group:   cli.GroupUpkeep,
		Summary: "Update AgentBell to the latest release",
		Usage: `Usage: agentbell update [--check] [--version vX.Y.Z] [--yes] [--json] [--pause]

Updates this copy of AgentBell to the latest release from GitHub, after checking
the download's checksum. A copy built with 'go install' is updated with Go
instead: update says which command.
It runs only when you run it.

Flags:
  --check            only say whether a newer release exists
  --version vX.Y.Z   install that release instead of the latest (also an older one)
  --yes              don't ask before updating
  --json             print one JSON document instead of text
  --pause            at the end, wait for Enter (the tray's Update window)
`,
		Flags: func(fs *flag.FlagSet) {
			fs.BoolVar(&o.check, "check", false, "")
			fs.StringVar(&o.version, "version", "", "")
			fs.BoolVar(&o.yes, "yes", false, "")
			fs.BoolVar(&o.asJSON, "json", false, "")
			fs.BoolVar(&o.pause, "pause", false, "")
		},
		Run: func(ctx context.Context, env cli.Env, args []string) error {
			if len(args) > 0 {
				return cli.ExtraArgument(args[0])
			}
			if o.version != "" && !tagPattern.MatchString(o.version) {
				return cli.UsageError(fmt.Sprintf("--version %q is not a release tag like v1.2.3", o.version))
			}
			if o.pause && o.asJSON {
				return cli.UsageError("--pause goes with the text report, not --json")
			}
			err := d.run(ctx, env, o)
			if o.pause && cli.StdinIsTerminal(env.Stdin) {
				// D18: the window the Tray opened stays until the user has read it, the error too.
				if err != nil {
					fmt.Fprintln(env.Stdout, env.Style().Mark(ui.MarkProblem), err.Error())
				}
				fmt.Fprintln(env.Stdout, env.Style().Dim("Press Enter to close."))
				_, _ = bufio.NewReader(env.Stdin).ReadString('\n')
			}
			return err
		},
	}
}

func (d Deps) run(ctx context.Context, env cli.Env, o options) error {
	goos, goarch := d.GOOS, d.GOARCH
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	exeOf := d.Executable
	if exeOf == nil {
		exeOf = executable
	}
	exe, err := exeOf()
	if err != nil {
		return &cli.Error{Code: codePermission, Exit: exitFailure, Message: "can't tell where this program is: " + err.Error()}
	}
	homeOf := d.Home
	if homeOf == nil {
		homeOf = os.UserHomeDir
	}
	home, _ := homeOf()
	current := env.Build.Version
	if current == "" {
		current = "dev"
	}
	doc := report{SchemaVersion: 1, Method: DetectMethod(exe, goos, env.Getenv, home), Current: current}

	// A go install copy is Go's to update: refused before any request (INV-05).
	if doc.Method != Standalone {
		doc.Result, doc.Command = "refused", doc.Method.Command()
		if o.asJSON {
			writeJSON(env.Stdout, doc)
		}
		return &cli.Error{Code: codeManaged, Exit: exitFailure,
			Message: fmt.Sprintf("installed with %s; update it with: %s", doc.Method, doc.Command)}
	}

	c := newClient(d.Get, current)
	base := strings.TrimRight(env.Getenv(baseVar), "/")
	if base == "" {
		base = defaultBase
	}
	tag := o.version
	if tag == "" {
		if tag, err = c.latest(ctx, base); err != nil {
			return err
		}
	}
	doc.Latest = strings.TrimPrefix(tag, "v")
	order := compare(doc.Latest, current)
	switch {
	case order == 0 || (order < 0 && o.version == ""):
		doc.Result = "up-to-date"
		return finish(env, o, doc, ui.MarkOK, fmt.Sprintf("agentbell %s is up to date.", current))
	case o.check:
		doc.Result = "available"
		return finish(env, o, doc, ui.MarkUpdate, fmt.Sprintf("agentbell %s is available (you have %s). Run: agentbell update", doc.Latest, current))
	}

	if !o.yes {
		question := fmt.Sprintf("Update agentbell %s → %s?", current, doc.Latest)
		if order < 0 {
			question = fmt.Sprintf("Downgrade agentbell %s → %s?", current, doc.Latest)
		}
		yes, err := env.Confirm(question, "--yes")
		if err != nil || !yes {
			return err // no: nothing changed, exit 0
		}
	}

	// The new copy is written next to the old one, so the folder must take a file.
	dir := filepath.Dir(exe)
	if probe, err := os.CreateTemp(dir, ".agentbell-update-*"); err != nil {
		return &cli.Error{Code: codePermission, Exit: exitFailure, Message: fmt.Sprintf(
			"can't write to %s; run the install script again, or ask whoever installed AgentBell there", dir)}
	} else {
		_ = probe.Close()
		_ = os.Remove(probe.Name())
	}

	asset := "agentbell_" + goos + "_" + goarch + ".tar.gz"
	name := "agentbell"
	if goos == "windows" {
		asset = "agentbell_" + goos + "_" + goarch + ".zip"
		name = "agentbell.exe"
	}
	archive, err := c.download(ctx, base+"/download/"+tag+"/"+asset, maxDownload, codeArchive)
	if err != nil {
		return err
	}
	sums, err := c.download(ctx, base+"/download/"+tag+"/checksums.txt", maxChecksums, codeChecksum)
	if err != nil {
		return err
	}
	if err := checkSum(archive, sums, asset); err != nil {
		return err
	}
	binary, err := extract(archive, asset, name)
	if err != nil {
		return err
	}

	fresh := exe + ".new"
	if err := os.WriteFile(fresh, binary, 0o755); err != nil {
		_ = os.Remove(fresh)
		return &cli.Error{Code: codePermission, Exit: exitFailure, Message: fmt.Sprintf("can't write %s: %v", fresh, err)}
	}
	verifyFor := d.VerifyFor
	if verifyFor == 0 {
		verifyFor = defaultVerifyFor
	}
	if err := verify(ctx, fresh, doc.Latest, verifyFor); err != nil {
		_ = os.Remove(fresh)
		return err
	}
	rename := d.Rename
	if rename == nil {
		rename = os.Rename
	}
	if err := swap(rename, exe, fresh, goos); err != nil {
		return err
	}
	doc.Result = "updated"
	// A running Tray is the old program: it is started again from the new one (D17). That it
	// can't be is a line to act on, not a failed update.
	restarted, trayErr := false, error(nil)
	if d.TrayRunning != nil && d.RestartTray != nil && d.TrayRunning(env) {
		if trayErr = d.RestartTray(ctx, env, exe); trayErr == nil {
			restarted = true
		}
	}
	doc.TrayRestarted = &restarted
	err = finish(env, o, doc, ui.MarkOK, fmt.Sprintf("Updated agentbell %s → %s.", current, doc.Latest))
	if !o.asJSON {
		switch {
		case restarted:
			fmt.Fprintln(env.Stdout, env.Style().Mark(ui.MarkOK), "Restarted the tray.")
		case trayErr != nil:
			fmt.Fprintln(env.Stdout, env.Style().Mark(ui.MarkWarn), "Restart the tray: agentbell tray --stop, then agentbell tray")
		}
	}
	return err
}

// finish prints the outcome as the JSON document, or as one line of text after its mark (D16).
func finish(env cli.Env, o options, doc report, mark ui.Mark, line string) error {
	if o.asJSON {
		writeJSON(env.Stdout, doc)
	} else {
		fmt.Fprintln(env.Stdout, env.Style().Mark(mark), line) // a failed write means stdout was closed: not an error
	}
	return nil
}

func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// Response is what update reads of an HTTP answer.
type Response struct {
	Status   int    // 200, 302, 404, …
	Location string // the Location header, if any
	Body     io.ReadCloser
}

// Get sends one GET request for target with the User-Agent agent, following redirects when
// follow is true. The client is the OS's (get_windows.go, get_http.go): Windows' own HTTP stack
// keeps TLS out of the Windows binary, which would otherwise outgrow the 10 MiB budget.
type Get func(ctx context.Context, target, agent string, follow bool) (*Response, error)

// client makes update's requests: "latest" without following its redirect, downloads with.
type client struct {
	send  Get
	agent string
}

func newClient(get Get, version string) client {
	if get == nil {
		get = defaultGet
	}
	return client{send: get, agent: "agentbell/" + version}
}

// status is an HTTP status code as a message shows it.
func status(code int) string { return "HTTP " + strconv.Itoa(code) }

// get sends one GET request.
func (c client) get(ctx context.Context, target string, follow bool) (*Response, error) {
	resp, err := c.send(ctx, target, c.agent, follow)
	if err != nil {
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			return nil, ctx.Err() // Ctrl+C
		}
		return nil, &cli.Error{Code: codeNetwork, Exit: exitFailure, Message: fmt.Sprintf("can't reach %s: %s", target, reason(err))}
	}
	return resp, nil
}

// latest returns the tag that GitHub's "latest" redirect names (D2).
func (c client) latest(ctx context.Context, base string) (string, error) {
	target := base + "/latest"
	resp, err := c.get(ctx, target, false)
	if err != nil {
		return "", err
	}
	_ = resp.Body.Close()
	if resp.Status >= 500 {
		return "", &cli.Error{Code: codeNetwork, Exit: exitFailure, Message: fmt.Sprintf("%s answered %s", target, status(resp.Status))}
	}
	location := resp.Location
	if resp.Status < 300 || resp.Status >= 400 || location == "" {
		return "", &cli.Error{Code: codeNotFound, Exit: exitFailure, Message: fmt.Sprintf("%s names no latest release (%s)", target, status(resp.Status))}
	}
	u, err := url.Parse(location)
	tag := ""
	if err == nil {
		tag = path.Base(u.Path)
	}
	if !tagPattern.MatchString(tag) {
		return "", &cli.Error{Code: codeNotFound, Exit: exitFailure, Message: fmt.Sprintf("%s names no release tag: %q", target, location)}
	}
	return tag, nil
}

// download returns the body at target, at most limit bytes; a bigger one is tooBig's error.
func (c client) download(ctx context.Context, target string, limit int64, tooBig string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, downloadWait)
	defer cancel()
	resp, err := c.get(ctx, target, true)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.Status == 404:
		return nil, &cli.Error{Code: codeNotFound, Exit: exitFailure, Message: fmt.Sprintf("there is no %s (%s)", target, status(resp.Status))}
	case resp.Status != 200:
		return nil, &cli.Error{Code: codeNetwork, Exit: exitFailure, Message: fmt.Sprintf("%s answered %s", target, status(resp.Status))}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		if ctx.Err() != nil && errors.Is(context.Cause(ctx), context.Canceled) {
			return nil, context.Canceled
		}
		return nil, &cli.Error{Code: codeNetwork, Exit: exitFailure, Message: fmt.Sprintf("can't download %s: %s", target, reason(err))}
	}
	if int64(len(body)) > limit {
		return nil, &cli.Error{Code: tooBig, Exit: exitFailure, Message: fmt.Sprintf("%s is over %d MiB", target, limit>>20)}
	}
	return body, nil
}

// reason is why a request failed, in a few words.
func reason(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	var timeout interface{ Timeout() bool }
	if errors.As(err, &timeout) && timeout.Timeout() {
		return "no answer within " + strconv.Itoa(int(connectWait/time.Second)) + " s"
	}
	return err.Error()
}

// checkSum compares archive's SHA-256 with its line in checksums.txt (INV-02).
func checkSum(archive, sums []byte, asset string) error {
	got := sha256.Sum256(archive)
	have := hex.EncodeToString(got[:])
	for _, line := range strings.Split(string(sums), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == asset {
			if strings.EqualFold(fields[0], have) {
				return nil
			}
			return &cli.Error{Code: codeChecksum, Exit: exitFailure,
				Message: fmt.Sprintf("%s has SHA-256 %s, but checksums.txt says %s; nothing was changed", asset, have, fields[0])}
		}
	}
	return &cli.Error{Code: codeChecksum, Exit: exitFailure, Message: fmt.Sprintf("checksums.txt has no line for %s; nothing was changed", asset)}
}

// extract returns the file name at the root of archive, a .tar.gz or a .zip.
func extract(archive []byte, asset, name string) ([]byte, error) {
	bad := func(why string) error {
		return &cli.Error{Code: codeArchive, Exit: exitFailure, Message: fmt.Sprintf("%s %s", asset, why)}
	}
	read := func(r io.Reader) ([]byte, error) {
		b, err := io.ReadAll(io.LimitReader(r, maxDownload+1))
		switch {
		case err != nil:
			return nil, bad("is damaged: " + err.Error())
		case len(b) > maxDownload:
			return nil, bad("holds a program over 30 MiB")
		}
		return b, nil
	}
	if strings.HasSuffix(asset, ".zip") {
		zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, bad("is damaged: " + err.Error())
		}
		for _, f := range zr.File {
			if strings.TrimPrefix(f.Name, "./") == name && !f.FileInfo().IsDir() {
				rc, err := f.Open()
				if err != nil {
					return nil, bad("is damaged: " + err.Error())
				}
				defer func() { _ = rc.Close() }()
				return read(rc)
			}
		}
		return nil, bad("holds no " + name)
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, bad("is damaged: " + err.Error())
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, bad("holds no " + name)
		}
		if err != nil {
			return nil, bad("is damaged: " + err.Error())
		}
		if strings.TrimPrefix(h.Name, "./") == name && h.Typeflag == tar.TypeReg {
			return read(tr)
		}
	}
}

// verify runs `<fresh> version --json` and requires the version that was asked for.
func verify(ctx context.Context, fresh, want string, wait time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	var out bytes.Buffer
	code, err := platform.RunBounded(ctx, []string{fresh, "version", "--json"}, platform.RunOptions{Stdout: &out})
	fail := func(why string) error {
		return &cli.Error{Code: codeVerify, Exit: exitFailure, Message: "the downloaded agentbell " + why + "; nothing was changed"}
	}
	switch {
	case err != nil && ctx.Err() != nil:
		return fail(fmt.Sprintf("didn't answer within %d s", int(wait/time.Second)))
	case err != nil:
		return fail("can't run: " + err.Error())
	case code != 0:
		return fail(fmt.Sprintf("exited with code %d", code))
	}
	var v struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(out.Bytes(), &v) != nil || v.Version != want {
		return fail(fmt.Sprintf("says it is version %q, not %s", v.Version, want))
	}
	return nil
}

// swap puts fresh in exe's place. On Unix a rename replaces even a running program; on Windows
// the running one moves aside to <exe>.old first, and comes back when the new one can't go in.
func swap(rename func(string, string) error, exe, fresh, goos string) error {
	failed := func(err error) error {
		_ = os.Remove(fresh)
		return &cli.Error{Code: codeSwap, Exit: exitFailure, Message: fmt.Sprintf("can't put the new agentbell in place: %v; the old one is unchanged", err)}
	}
	if goos != "windows" {
		if err := rename(fresh, exe); err != nil {
			return failed(err)
		}
		return nil
	}
	old := exe + ".old"
	_ = os.Remove(old) // one left from before, if it is no longer running
	if err := rename(exe, old); err != nil {
		return failed(err)
	}
	if err := rename(fresh, exe); err != nil {
		if back := rename(old, exe); back != nil {
			_ = os.Remove(fresh)
			return &cli.Error{Code: codeSwap, Exit: exitFailure, Message: fmt.Sprintf(
				"can't put the new agentbell in place (%v), nor the old one back (%v): it is at %s", err, back, old)}
		}
		return failed(err)
	}
	return nil
}

// compare orders two versions: negative when a is older than b. "dev" is older than any release.
func compare(a, b string) int {
	pa, pb := parse(a), parse(b)
	for i := range 3 {
		if pa.n[i] != pb.n[i] {
			return pa.n[i] - pb.n[i]
		}
	}
	switch {
	case pa.pre == pb.pre:
		return 0
	case pa.pre == "":
		return 1 // a release comes after its pre-releases
	case pb.pre == "":
		return -1
	}
	return strings.Compare(pa.pre, pb.pre)
}

type version struct {
	n   [3]int
	pre string
}

func parse(v string) version {
	m := tagPattern.FindStringSubmatch("v" + strings.TrimPrefix(v, "v"))
	if m == nil {
		return version{n: [3]int{-1, -1, -1}} // dev, or something unknown: older than any release
	}
	var p version
	for i := range 3 {
		p.n[i], _ = strconv.Atoi(m[i+1])
	}
	p.pre = strings.TrimPrefix(m[4], "-")
	return p
}

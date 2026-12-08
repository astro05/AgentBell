// SPDX-License-Identifier: MIT

// Command checksize fails when an agentbell binary is bigger than 10 MiB (SPEC-001 INV-08). It
// checks every file named agentbell or agentbell.exe under the folders given, and prints each size
// so CI shows the trend.
//
//	go run ./tools/checksize <folder>...
package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// limit is 10 MiB, PRD N1's size budget per binary.
const limit = 10 << 20

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(dirs []string, stdout, stderr io.Writer) int {
	if len(dirs) == 0 {
		fmt.Fprintln(stderr, "usage: checksize <folder>...")
		return 2
	}
	found, tooBig := 0, 0
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || (d.Name() != "agentbell" && d.Name() != "agentbell.exe") {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			found++
			verdict := "ok"
			if info.Size() > limit {
				tooBig++
				verdict = fmt.Sprintf("over the %d-byte limit", limit)
			}
			fmt.Fprintf(stdout, "%s: %d bytes, %s\n", path, info.Size(), verdict)
			return nil
		})
		if err != nil {
			fmt.Fprintf(stderr, "checksize: %v\n", err)
			return 1
		}
	}
	switch {
	case found == 0:
		fmt.Fprintf(stderr, "checksize: no agentbell binaries found in %v\n", dirs)
		return 1
	case tooBig > 0:
		fmt.Fprintf(stderr, "checksize: %d of %d binaries are over %d bytes\n", tooBig, found, limit)
		return 1
	}
	return 0
}

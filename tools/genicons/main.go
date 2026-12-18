// SPDX-License-Identifier: MIT

// Command genicons writes the Tray icon as PNG files (SPEC-Tray-001 D12): the bell of
// internal/tray/icon in each state, muted or not, in each of icon.Sizes. The program draws the
// icon itself at run time; these files are its reference images, committed in
// internal/tray/icon/testdata so a change to the drawing shows in review and in the test of AC-23.
// `go generate ./internal/tray/icon` runs it.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"image/png"
	"os"
	"path/filepath"

	"github.com/astro05/AgentBell/internal/tray/icon"
)

func main() {
	out := flag.String("o", ".", "the folder to write the images to")
	flag.Parse()
	for _, state := range icon.States {
		for _, muted := range []bool{false, true} {
			for _, size := range icon.Sizes {
				var b bytes.Buffer
				if err := png.Encode(&b, icon.Draw(state, muted, size)); err != nil {
					fail(err)
				}
				if err := os.WriteFile(filepath.Join(*out, name(state, muted, size)), b.Bytes(), 0o644); err != nil {
					fail(err)
				}
			}
		}
	}
}

// name is the file name of one image.
func name(state string, muted bool, size int) string {
	if muted {
		return fmt.Sprintf("%s-muted-%d.png", state, size)
	}
	return fmt.Sprintf("%s-%d.png", state, size)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "genicons:", err)
	os.Exit(1)
}

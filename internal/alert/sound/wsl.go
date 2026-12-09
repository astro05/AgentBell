// SPDX-License-Identifier: MIT

package sound

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/astro05/AgentBell/internal/platform"
)

// wslPathWait is how long `wslpath -w` may take (SPEC-Alert-001 §2.3).
const wslPathWait = time.Second

// hostPlayer plays a Sound in WSL through the Windows host's Windows PowerShell, on the Windows
// path of its file (D8). wslPath turns a WSL path into that Windows path.
type hostPlayer struct {
	powershell string
	wslPath    func(ctx context.Context, path string) (string, error)
}

func newHostPlayer(powershell string) Player {
	return hostPlayer{powershell: powershell, wslPath: wslPath}
}

func (hostPlayer) Name() string { return "powershell.exe" }

func (h hostPlayer) Play(ctx context.Context, s Sound) error {
	argv, err := h.command(ctx, s.Path)
	if err != nil {
		return err
	}
	code, err := platform.RunBounded(ctx, argv, platform.RunOptions{})
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("powershell.exe exited with code %d", code)
	}
	return nil
}

// command returns how the host's PowerShell plays the file at path. The Windows path reaches the
// script only as base64, which the script decodes itself: no file name is ever part of the
// script's source (INV-06).
func (h hostPlayer) command(ctx context.Context, path string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, wslPathWait)
	defer cancel()
	windows, err := h.wslPath(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("wslpath: %w", err)
	}
	script := `$ErrorActionPreference = 'Stop'
$path = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('` + base64.StdEncoding.EncodeToString([]byte(windows)) + `'))
$player = New-Object Media.SoundPlayer $path
$player.PlaySync()
`
	return []string{h.powershell, "-NoProfile", "-NonInteractive", "-EncodedCommand", platform.PowerShellEncoded(script)}, nil
}

// wslPath runs `wslpath -w path` and returns the Windows path it prints.
func wslPath(ctx context.Context, path string) (string, error) {
	var out bytes.Buffer
	code, err := platform.RunBounded(ctx, []string{"wslpath", "-w", path}, platform.RunOptions{Stdout: &out})
	if err != nil {
		return "", err
	}
	windows := strings.TrimRight(out.String(), "\r\n")
	if code != 0 || windows == "" {
		return "", errors.New("it gave no Windows path for " + path)
	}
	return windows, nil
}

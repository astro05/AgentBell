# AgentBell

**Never miss the moment your AI coding agent is done, or waiting for you.**

AgentBell plays a sound, and can show a desktop notification, when an AI coding agent finishes its turn, needs your input or permission, or stops on an error. It is one small program for Windows, macOS and Linux, and works with the agents you already use.

> **Status:** version 1 is being prepared. Until the first release is published, the install commands below have nothing to download; build from source instead (*Install → From source*).

## What it does

- **Alerts:** a short sound when an agent is `done`, `waiting` for you, or hits an `error`. A desktop notification saying which agent and why is optional.
- **Works with many agents:** `agentbell setup` finds the agents on your machine and adds a small hook to each one's own settings. `agentbell uninstall` removes exactly what it added and nothing else.
- **Safe with your settings:** it keeps comments and formatting, writes atomically, keeps a backup, and refuses rather than guess when a file can't be read.
- **Never slows your agent:** the hook hands off and returns in milliseconds; the sound plays in the background.
- **Lightweight:** a single file under 10 MB, with no runtime or extra tools to install, and nothing running between alerts.
- **Private:** no telemetry, no accounts. It never uses the network, except for `agentbell update`, and only when you run it.

## Install

None of these need admin rights. Each installs one file, `agentbell`.

### macOS

```sh
curl -fsSL https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.sh | sh
```

or with Homebrew:

```sh
brew install astro05/tap/agentbell
```

The script installs into `~/.local/bin` and adds that folder to your shell's PATH if it isn't there yet (one line, marked `# added by AgentBell installer`). Options: `sh -s -- --version v1.2.3`, `--bin-dir DIR`, `--no-modify-path`, `--no-setup`.

### Linux

```sh
curl -fsSL https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.sh | sh
```

or with Homebrew on Linux: `brew install astro05/tap/agentbell`. The script works with `curl` or `wget`, under `sh`, `bash`, `dash` or BusyBox (Alpine too).

### Windows

In PowerShell (Windows PowerShell 5.1 or PowerShell 7):

```powershell
irm https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.ps1 | iex
```

It installs into `%LOCALAPPDATA%\Programs\agentbell` and adds that folder to your user `Path`. Or use a package manager:

```powershell
scoop bucket add astro05 https://github.com/astro05/scoop-bucket; scoop install agentbell
winget install astro05.AgentBell
```

### From source

With Go installed:

```sh
go install github.com/astro05/AgentBell/cmd/agentbell@latest
```

### Then

```sh
agentbell setup     # pick the agents to alert you about
agentbell test      # hear the sounds
agentbell status    # see what is set up
agentbell doctor    # if something doesn't work: what AgentBell finds on this machine
```

The installers offer to run `agentbell setup` for you when they can ask you in a terminal.

## Update

| Installed with | Update with |
|---|---|
| the install script (macOS, Linux, Windows) | `agentbell update` |
| Homebrew | `brew upgrade agentbell` |
| Scoop | `scoop update agentbell` |
| WinGet | `winget upgrade astro05.AgentBell` |
| `go install` | `go install github.com/astro05/AgentBell/cmd/agentbell@latest` |

`agentbell update --check` only says whether a newer release exists. `update` checks the download's checksum before it replaces anything, and tells you the right command when a package manager installed AgentBell.

## Uninstall

First `agentbell uninstall --all --purge` removes every hook AgentBell added and its own files (settings, logs). Then remove the program the way you installed it:

| Installed with | Remove with |
|---|---|
| the install script (macOS, Linux) | `curl -fsSL https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.sh \| sh -s -- --uninstall` |
| the install script (Windows) | `$env:AGENTBELL_UNINSTALL=1; irm https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.ps1 \| iex` |
| Homebrew | `brew uninstall agentbell` |
| Scoop | `scoop uninstall agentbell` |
| WinGet | `winget uninstall astro05.AgentBell` |
| `go install` | `rm "$(go env GOPATH)/bin/agentbell"` |

The install scripts' `--uninstall` runs `agentbell uninstall --all --purge` itself, then deletes the program and only its own PATH line or entry.

## Verify a download

Every release lists the SHA-256 of each archive in `checksums.txt`. The installers and `agentbell update` always check it. To check by hand:

```sh
sha256sum --check --ignore-missing checksums.txt      # Linux
shasum -a 256 agentbell_darwin_arm64.tar.gz           # macOS: compare with its line in checksums.txt
```

`checksums.txt` is signed with [Sigstore](https://www.sigstore.dev/) by the release workflow, with no key to leak. Check the signature with [cosign](https://github.com/sigstore/cosign) (replace `v1.2.3` with the release's tag):

```sh
cosign verify-blob checksums.txt --bundle checksums.txt.sigstore.json \
  --certificate-identity "https://github.com/astro05/AgentBell/.github/workflows/release.yml@refs/tags/v1.2.3" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

Each archive also has a build provenance attestation, made by GitHub when the release workflow built it, and an SPDX SBOM (`<archive>.sbom.json`):

```sh
gh attestation verify agentbell_linux_amd64.tar.gz --repo astro05/AgentBell
```

## Agents

| Support | Agents |
|---|---|
| First | Claude Code, Codex CLI, Gemini CLI, Antigravity CLI, GitHub Copilot CLI, OpenCode, Grok Build |
| Next | Qwen Code, Kimi Code CLI, Augment Auggie, Devin, Kiro, Mistral Vibe, Aider, Cline, Amp |
| Any other command | `agentbell run -- <command>` alerts when the command exits |

`agentbell setup` shows the agents it finds and asks which to set up; `agentbell status` shows each agent's hooks, and anything you still need to do once (see *Troubleshooting*). Agent names are trademarks of their owners and are used only to say which tools AgentBell works with.

## Troubleshooting

`agentbell doctor` shows what AgentBell finds on your machine (settings, sound players, notification paths, each agent's hooks, the recent log) with a hint for each problem. `agentbell doctor --json` gives the same as JSON, to attach to an issue.

- **No sound on Linux:** AgentBell plays through `pw-play` (PipeWire), `paplay` (PulseAudio) or `aplay` (ALSA). Install one of them, then run `agentbell test`.
- **No notifications on macOS:** macOS shows AgentBell's notifications as coming from Script Editor. Allow them once in System Settings › Notifications › Script Editor. Sounds don't need this permission.
- **macOS says the program can't be opened:** this happens only to an archive downloaded with a browser, which marks it as quarantined (Gatekeeper). The installers and Homebrew don't have this problem. Remove the mark with `xattr -d com.apple.quarantine ./agentbell`.
- **Windows SmartScreen warns about agentbell.exe:** this happens only to an archive downloaded with a browser: the releases aren't signed with a paid certificate. Choose *More info → Run anyway*, or run `Unblock-File .\agentbell.exe` in PowerShell. The installers, Scoop and WinGet don't have this problem.
- **PowerShell won't run a downloaded install.ps1:** the execution policy blocks script files (the `irm … | iex` one-liner is not affected). Run it with `powershell -ExecutionPolicy Bypass -File .\install.ps1`.
- **Codex doesn't run the hook:** Codex asks you to trust a new hook once. Run `/hooks` in Codex and trust AgentBell's; `agentbell status` shows `needs-trust` until you do. An update of AgentBell keeps the hook trusted.
- **Two sounds for one event:** the agent's own sound or notification is on too. `agentbell status` and `agentbell doctor` name the setting, so you can turn one of them off.
- **WSL:** alerts play and show on the Windows desktop; `agentbell doctor` shows the Windows PowerShell it uses.

## Platforms

Windows 10/11, macOS, and Linux (PipeWire, PulseAudio or ALSA; X11 or Wayland), on x64 and arm64. WSL works too: alerts appear on the Windows desktop.

## Originality

AgentBell is an independent, original project: its code, text, sounds and name are its own, and no other project's code, documentation or sound designs were copied into it. Agent names appear only to say which tools it works with. The libraries it uses, and their licences, are listed in `THIRD_PARTY_NOTICES.txt` in every release archive.

## License

[MIT](LICENSE). Contributions are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md).

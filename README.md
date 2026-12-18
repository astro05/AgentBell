<h1 align="center">AgentBell</h1>

<p align="center">
  <strong>Never miss the moment your AI coding agent is done, or waiting for you.</strong>
</p>

<p align="center">
  <a href="https://github.com/astro05/AgentBell/actions/workflows/ci.yml"><img src="https://github.com/astro05/AgentBell/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/astro05/AgentBell/releases/latest"><img src="https://img.shields.io/github/v/release/astro05/AgentBell" alt="Latest release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/astro05/AgentBell" alt="MIT license"></a>
  <img src="https://img.shields.io/badge/platforms-Windows%20%7C%20macOS%20%7C%20Linux-informational" alt="Windows, macOS and Linux">
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#agents">Agents</a> ·
  <a href="#troubleshooting">Troubleshooting</a>
</p>

AgentBell plays a sound, and can show a desktop notification, when your AI coding agent finishes its turn, needs your input or permission, or stops on an error. It is one small program for Windows, macOS and Linux, and works with the agents you already use.

<!-- Demo GIF goes here once recorded (docs/images/hero.gif):
<p align="center">
  <img src="docs/images/hero.gif" alt="Claude Code finishes a turn and AgentBell shows a 'finished' notification" width="720">
</p>
-->

## Why AgentBell

- 🔔 **Three clear alerts:** `done`, `waiting` for you, or `error`, each with its own sound. Desktop notifications are optional.

  <p align="center">
    <img src="docs/images/notify-done.png" alt="Notification: Claude Code · my-app: finished. The agent finished its turn." width="32%">
    <img src="docs/images/notify-waiting.png" alt="Notification: Claude Code · my-app: needs your input. The agent is waiting for your input or permission." width="32%">
    <img src="docs/images/notify-error.png" alt="Notification: Claude Code · my-app: error. The agent stopped with an error." width="32%">
  </p>

- 🤖 **Works with 16 agents:** `agentbell setup` finds them and adds a small hook to each one. `agentbell uninstall` removes exactly what it added.
- 🛡️ **Safe with your settings:** keeps comments and formatting, writes atomically, and keeps a backup.
- ⚡ **Never slows your agent:** the hook returns in milliseconds and the sound plays in the background.
- 🪶 **Lightweight:** one file under 10 MB, no runtime, nothing running between alerts.
- 🔒 **Private:** no telemetry, no accounts, no network use except `agentbell update`.

## Install

One command. Nothing to install first, and no admin rights: the script downloads the right build, checks its checksum and puts `agentbell` on your PATH.

### macOS

```sh
curl -fsSL https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.sh | sh
```

### Linux

```sh
curl -fsSL https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.sh | sh
```

Works with `curl` or `wget`, under `sh`, `bash`, `dash` or BusyBox (Alpine too).

### Windows

In PowerShell (5.1, built into Windows 10 and 11, or 7):

```powershell
irm https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.ps1 | iex
```

<details>
<summary><strong>Where it installs, and options</strong></summary>

| | macOS and Linux | Windows |
|---|---|---|
| Folder | `~/.local/bin` | `%LOCALAPPDATA%\Programs\agentbell` |
| PATH | one line in your shell profile, marked `# added by AgentBell installer` | your user `Path` |
| A given version | `sh -s -- --version v1.2.3` | `$env:AGENTBELL_VERSION='v1.2.3'` |
| Another folder | `--bin-dir DIR` | `$env:AGENTBELL_INSTALL_DIR='DIR'` |
| Leave PATH alone | `--no-modify-path` | `$env:AGENTBELL_NO_MODIFY_PATH=1` |
| Don't offer setup | `--no-setup` | `$env:AGENTBELL_NO_SETUP=1` |

</details>

## Quick start

The installer offers to run `agentbell setup` for you. It ticks the agents it finds on your machine:

<p align="center">
  <img src="docs/images/setup.png" alt="agentbell setup lists the supported agents, with the ones found on this machine ticked" width="720">
</p>

Afterwards:

| Command | What it does |
|---|---|
| `agentbell setup` | Pick the agents to alert you about |
| `agentbell test` | Hear the sounds; `agentbell test --sound ping` plays one |
| `agentbell status` | See what is set up |
| `agentbell doctor` | Find out why something doesn't work |
| `agentbell run -- <command>` | Alert when any other command exits |
| `agentbell help` | List every command; `agentbell help <command>` shows a command's flags and examples |

## Tray

```sh
agentbell tray
```

A bell in the taskbar (Windows), the menu bar (macOS) or the panel (Linux) that shows your agents at a glance. It is opt-in: nothing runs until you start it. `agentbell tray --autostart on` starts it when you sign in, and `agentbell tray --stop` closes it.

- The icon counts the agents that are working and those waiting for you, and turns amber when one waits. On Windows the bell takes the taskbar's own colour, with a green dot while an agent works and an amber one while one waits, and the taskbar shows **Agents** with three counts left of the ^ arrow: running (green), waiting (amber) and done (grey). Click them for the menu. They step aside when the app buttons need the room or a full-screen app is in front. Turn them off or on with **Settings › Counts on taskbar** (or `agentbell config set tray.taskbarCounts false`).
- Its menu lists each agent with its project, its state (running, waiting or done, with a coloured dot) and how long it has been so, those waiting for you first. Pick one to bring it forward: **Go to**.
- From the same menu: **Mute** everything for a while, mute one project or give it its own sound (**Projects**), and in **Settings** pick the sound (**Default Sound**: chime, bell, or one of the short ones, ping, blip, trill, knock and wood, each played as you pick it), turn the sound or desktop notifications on or off, see which agents are connected and connect the others (**Agents**, which runs `agentbell setup` for them), update AgentBell (it opens a window running `agentbell update`), start the tray with your sign-in, or run `agentbell doctor`.
- On Windows 11 the bell is put on the taskbar the first time it shows, rather than under the ^ arrow. If you hide it there (Settings › Personalization › Taskbar › Other system tray icons), it stays hidden.
- Clicking a desktop notification goes to its agent too, on Windows, and on Linux while the tray runs. On Windows the click goes straight to the running tray; with no tray running, Windows starts `agentbell go` for it.

How far Go to gets depends on where the agent runs:

| Where the agent runs | Go to brings forward |
|---|---|
| Windows Terminal, classic console (Windows), Terminal.app and iTerm2 (macOS), Konsole (Linux), WezTerm, kitty, tmux | the exact tab or pane |
| VS Code's terminal, and Claude Code's own VS Code panel, with the AgentBell helper (see below) | the exact terminal tab or Claude Code session, in the right window |
| VS Code, Cursor, Windsurf, JetBrains IDEs (their terminal, or their own agent panel) | the editor window of the project, not its terminal tab |
| Other terminals on Linux with X11, sway or Hyprland | the terminal window |
| Other terminals on macOS | the app; find the tab yourself |
| GNOME on Wayland | nothing: the system doesn't let other programs bring a window forward |

In Windows Terminal, Go to picks the agent's tab and, in a tab split into panes, the agent's pane. When that pane isn't the tab's active one, Go to makes each pane active in turn until it finds it, which takes about a quarter of a second; the tabs it passes through keep their active pane.

VS Code has no way for another program to pick one of its terminal tabs, so AgentBell can add a small helper extension to it: tray › Settings › **VS Code terminal tabs** (shown when VS Code's `code` command is found). It installs the extension with `code --install-extension`; untick it to remove it. Open VS Code windows pick it up without a reload. On Go to, each window's helper looks for a terminal whose shell runs the agent; the one that has it shows that tab and tells AgentBell which window to bring forward. For Claude Code in its own VS Code panel, AgentBell looks up the session's id (Claude Code keeps it in `~/.claude/sessions/<pid>.json`), and the window whose extensions started that Claude Code shows the session with Claude Code's own command, in its tab or side bar, wherever you keep it. When AgentBell brings a newer helper, the tray installs it when it starts; open VS Code windows use it after their next reload (Developer: Reload Window). The helper only reads and writes small files in AgentBell's own folder (`vscode` next to `sessions`); it starts nothing and sends nothing anywhere.

On macOS, the first Go to into Terminal.app or iTerm2 asks you to let AgentBell control it (System Settings › Privacy & Security › Automation); without that, Go to only brings the app forward. Notifications on macOS can't be clicked through to an agent. On Linux the panel needs StatusNotifierItem support: on GNOME, the AppIndicator extension.

## Update

```sh
agentbell update
```

The same on every system. `agentbell update --check` only says whether a newer release exists. The download's checksum is checked before anything is replaced, and your agents' hooks keep working. A running tray is started again from the new version.

To go back to a version without the tray, run `agentbell uninstall --all` with the newer version first, then install the older one and run its `agentbell setup`: the newer hooks would make an older AgentBell alert on every prompt.

## Uninstall

| System | Command |
|---|---|
| macOS, Linux | `curl -fsSL https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.sh \| sh -s -- --uninstall` |
| Windows | `$env:AGENTBELL_UNINSTALL=1; irm https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.ps1 \| iex` |

It closes the tray and removes its sign-in entry, then every hook AgentBell added, its settings and logs, the program, and its own PATH line or entry.

## Agents

| Support | Agents |
|---|---|
| First | Claude Code, Codex CLI, Gemini CLI, Antigravity CLI, GitHub Copilot CLI, OpenCode, Grok Build |
| Next | Qwen Code, Kimi Code CLI, Augment Auggie, Devin, Kiro, Mistral Vibe, Aider, Cline, Amp |
| Anything else | `agentbell run -- <command>` alerts when the command exits |

## Troubleshooting

Start with `agentbell doctor`: it checks your settings, sound players, notifications, each agent's hooks and the recent log, with a hint for each problem. `agentbell doctor --json` gives the same output to attach to an issue.

<details>
<summary>Example output</summary>

<p align="center">
  <img src="docs/images/doctor.png" alt="agentbell doctor output: settings, sound players, notifications, two outdated hooks with the command that fixes each, and the log" width="720">
</p>

</details>

- **No sound on Linux:** install `pw-play` (PipeWire), `paplay` (PulseAudio) or `aplay` (ALSA), then run `agentbell test`.
- **No notifications on macOS:** they appear as coming from Script Editor. Allow them once in System Settings › Notifications › Script Editor.
- **macOS says the program can't be opened:** only an archive downloaded with a browser is quarantined by Gatekeeper. Run `xattr -d com.apple.quarantine ./agentbell`, or use the install script.
- **Windows SmartScreen warns about agentbell.exe:** only an archive downloaded with a browser gets this warning. Choose *More info → Run anyway*, run `Unblock-File .\agentbell.exe`, or use the install script.
- **PowerShell won't run a downloaded install.ps1:** run it with `powershell -ExecutionPolicy Bypass -File .\install.ps1`. The `irm … | iex` command is not affected.
- **Codex doesn't run the hook:** Codex asks you to trust a new hook once. Run `/hooks` in Codex and trust AgentBell's; `agentbell status` shows `needs-trust` until you do.
- **An agent doesn't find AgentBell** (no alert after a turn, or `agentbell status` shows `stale` or "not on PATH"): open a new terminal and restart the agent, so it sees AgentBell on your PATH. If AgentBell was moved or reinstalled somewhere else, run `agentbell setup` again: some hooks call it by its full path. `agentbell status` should then show `installed` for that agent.
- **Two sounds for one event:** the agent's own sound is on too. `agentbell status` names the setting to turn off.
- **WSL:** alerts play and show on the Windows desktop.

## Verify a download

The installers and `agentbell update` always check each archive against `checksums.txt`. To check a release yourself, verify its [Sigstore](https://www.sigstore.dev/) signature with [cosign](https://github.com/sigstore/cosign) (replace `v1.2.3` with the release's tag):

```sh
cosign verify-blob checksums.txt --bundle checksums.txt.sigstore.json \
  --certificate-identity "https://github.com/astro05/AgentBell/.github/workflows/release.yml@refs/tags/v1.2.3" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

Each archive also has a build provenance attestation and an SPDX SBOM (`<archive>.sbom.json`):

```sh
gh attestation verify agentbell_linux_amd64.tar.gz --repo astro05/AgentBell
```

## Platforms

Windows 10 and 11, macOS, and Linux (PipeWire, PulseAudio or ALSA; X11 or Wayland), on x64 and arm64. WSL works too.

## License

[MIT](LICENSE). Contributions are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md).

AgentBell is an independent project. Agent names are trademarks of their owners and are used only to say which tools it works with. The libraries it uses, and their licences, are listed in `THIRD_PARTY_NOTICES.txt` in every release archive.

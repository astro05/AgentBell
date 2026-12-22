<h1 align="center">🔔 AgentBell</h1>

<p align="center">
  <strong>Desktop notifications and sounds for Claude Code, Codex, Gemini CLI, Copilot CLI and other AI coding agents.</strong><br>
  Never miss the moment your agent is done, or waiting for you.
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
  <a href="#tray">Tray</a> ·
  <a href="#phone-alerts">Phone alerts</a> ·
  <a href="#agents">Agents</a> ·
  <a href="#troubleshooting">Troubleshooting</a> ·
  <a href="#faq">FAQ</a>
</p>

<p align="center">
  <img src="site/images/demo.gif" alt="AgentBell demo: Claude Code asks to allow an edit and a 'needs your input' notification appears, Gemini CLI's build fails and an 'error' notification appears, then the tray menu lists the waiting agent and brings its terminal forward." width="560">
</p>

AgentBell plays a sound and shows a desktop notification when your AI coding agent (Claude Code, Codex, Gemini CLI, GitHub Copilot and [12 more](#agents)) **finishes**, **needs you**, or **stops on an error**. One small program for Windows, macOS and Linux that works with the agents you already use.

## Why AgentBell

- 🔔 **Three clear alerts:** `done`, `waiting` and `error`, each with its own sound.
- 🤖 **16 agents:** `agentbell setup` finds them and adds a small hook; `agentbell uninstall` removes exactly that.
- 📍 **A tray that shows them all:** who is running, who waits for you, and one click to go there.
- 📱 **On your phone too:** the alert reaches you away from your desk, through the free ntfy app. [Three steps](#phone-alerts).
- 🖥️ **Apps and IDEs too:** the same alerts from [desktop apps and IDE extensions](#apps-and-ides) that run the agent's hooks.
- ⚡ **Never slows your agent:** the hook returns in milliseconds.
- 🪶 **Light and private:** one file under 10 MB, no telemetry, no account.

## Install

One command. Nothing to install first, and no admin rights.

### macOS

```sh
curl -fsSL https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.sh | sh
```

### Linux

```sh
curl -fsSL https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.sh | sh
```

### Windows

In PowerShell:

```powershell
irm https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.ps1 | iex
```

<details>
<summary><strong>Where it installs, and options</strong></summary>

The script downloads the right build, checks its checksum and puts `agentbell` on your PATH. On Linux it works with `curl` or `wget`, under `sh`, `bash`, `dash` or BusyBox (Alpine too); on Windows with PowerShell 5.1 or 7.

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

**1. Pick your agents.** The installer offers to run `agentbell setup`, which ticks the agents it finds. The first time, it also turns on desktop notifications and the tray, and [phone alerts](#phone-alerts):

<p align="center">
  <img src="docs/images/setup.png" alt="agentbell setup lists the supported agents, with the ones found on this machine ticked" width="720">
</p>

**2. Hear it.** `agentbell test` plays the sounds and shows a test notification:

<p align="center">
  <img src="docs/images/test.png" alt="agentbell test: the chime and bell sounds played and a desktop notification shown" width="720">
</p>

**3. Check it.** `agentbell status` shows each agent, whether its hook is in, and what to do next:

<p align="center">
  <img src="docs/images/status.png" alt="agentbell status: a table of the agents with Claude Code and Antigravity CLI hooked, Grok Build installed without a hook, and the next steps" width="720">
</p>

**4. Work as usual.** AgentBell rings when an agent is done or needs you.

| Command | What it does |
|---|---|
| `agentbell setup` | Pick the agents to alert you about |
| `agentbell test` | Hear the sounds; `--sound ping` plays one |
| `agentbell status` | See what is set up |
| `agentbell doctor` | Find out why something doesn't work |
| `agentbell tray` | Show your agents in the taskbar or menu bar |
| `agentbell phone` | Get the alerts on your phone too |
| `agentbell run -- <command>` | Alert when any other command exits |
| `agentbell help` | Every command; `agentbell help <command>` for its flags |

## Tray

```sh
agentbell tray
```

A bell in the taskbar (Windows), the menu bar (macOS) or the panel (Linux) that shows your agents at a glance: **running** in green, **waiting** for you in amber, **done** in grey.

<p align="center">
  <img src="docs/images/tray-taskbar.png" alt="Windows taskbar showing Agents: 1 running in green, 0 waiting in amber, 1 done in grey, next to the AgentBell bell with a green dot" width="375">
</p>

- **On from the first setup:** `agentbell setup` starts it and has it start when you sign in. Untick *Start with login* in its menu, or run `agentbell tray --autostart off`, to stop that; `agentbell tray --stop` closes it, and `agentbell tray` starts it again (`--autostart on` brings back the start at sign-in).
- **Click it** for a list of your agents, those waiting first. Pick one and **Go to** brings it forward.
- **From the menu:** mute for a while, mute a project or give it its own sound, pick the default sound, connect more agents, update, or run `agentbell doctor`.

<p align="center">
  <img src="docs/images/tray-menu.png" alt="The tray menu: AgentBell · 1 running · 1 waiting; Codex CLI · api-server waiting, Claude Code · my-app running, Gemini CLI · docs-site done; Clear done, Mute, Projects, Settings and Quit" width="494">
</p>

<details>
<summary><strong>Where Go to takes you</strong></summary>

| Where the agent runs | Go to brings forward |
|---|---|
| Windows Terminal, classic console (Windows), Terminal.app and iTerm2 (macOS), Konsole (Linux), WezTerm, kitty, tmux | the exact tab or pane |
| VS Code's terminal, and Claude Code's own VS Code panel, with the AgentBell helper (see below) | the exact terminal tab or Claude Code session, in the right window |
| VS Code, Cursor, Windsurf, JetBrains IDEs (their terminal, or their own agent panel) | the editor window of the project, not its terminal tab |
| Other terminals on Linux with X11, sway or Hyprland | the terminal window |
| Other terminals on macOS | the app; find the tab yourself |
| GNOME on Wayland | nothing: the system doesn't let other programs bring a window forward |

- **Windows Terminal:** Go to picks the agent's tab and, in a split tab, its pane.
- **VS Code:** turn on tray › Settings › **VS Code terminal tabs** to add a small helper extension that picks the right terminal tab or Claude Code session. It only reads and writes small files in AgentBell's own folder; it starts nothing and sends nothing anywhere. After AgentBell updates it, reload open windows (Developer: Reload Window).
- **macOS:** the first Go to into Terminal.app or iTerm2 asks you to allow it (System Settings › Privacy & Security › Automation). Notifications can't be clicked through to an agent.
- **Linux:** the panel needs StatusNotifierItem support; on GNOME, the AppIndicator extension.
- **Notifications:** clicking one goes to its agent on Windows, and on Linux while the tray runs.

</details>

<details>
<summary><strong>Taskbar counts on Windows</strong></summary>

The counts sit left of the ^ arrow and step aside when the app buttons need the room or a full-screen app is in front. Turn them off with **Settings › Counts on taskbar** (or `agentbell config set tray.taskbarCounts false`). On Windows 11 the bell goes on the taskbar the first time it shows; if you hide it there (Settings › Personalization › Taskbar › Other system tray icons), it stays hidden.

</details>

## Phone alerts

Away from your desk? AgentBell can also send the alert to your phone, through the free [ntfy](https://ntfy.sh) app. A new install has it on: the first `agentbell setup` turns it on, and from then on a short message goes to ntfy.sh each time an agent needs you (see [what the server sees](#does-it-slow-down-my-agent-or-send-my-data-anywhere)). To get those messages on your phone, subscribe once. To stop them: `agentbell phone off`.

```sh
agentbell phone
```

If you had AgentBell before phone alerts existed, they are off until you run `agentbell phone on`.

<p align="center">
  <img src="site/images/phone.gif" alt="How to get AgentBell's alerts on a phone: install the ntfy app, run agentbell phone to see your Channel name, tap + in the app and type the name. agentbell phone test sends a test alert, and from then on the phone shows 'Claude Code · my-app: needs your input' when an agent waits." width="560">
</p>

1. Install the **ntfy** app on your phone (Android or iPhone).
2. Run `agentbell phone`. It shows your **Channel name**, like `ab-7f3k-9q2x-w4m8`.
3. In the app, tap **+** and type that name. Then run `agentbell phone test` and a test alert arrives.

From then on your phone buzzes when an agent **needs your input or permission**, or **stopped on an error**. The sound and the desktop notification stay as they are.

| Command | What it does |
|---|---|
| `agentbell phone` | Show the Channel name and whether Phone alerts are on |
| `agentbell phone on` | Turn them on and send a test alert |
| `agentbell phone test` | Send a test alert |
| `agentbell phone off` | Turn them off; the name stays |
| `agentbell phone regenerate` | Make a new Channel name; the old one stops working at once |

The tray has the same under **Settings › Phone alerts**: *On*, *Also when an agent finishes*, and *Channel name…*, a small window with the name, a copy button and a button for a new name.

<details>
<summary><strong>What leaves your computer, and settings</strong></summary>

- **The Channel name works like a password.** Anyone who knows it can read and send your alerts, so keep it to yourself. AgentBell makes it on your computer from random bytes and shows it in full only in `agentbell phone` and the tray's window; `doctor`, `config list`, the log and error messages show it masked (`ab-7f3k-••••-••••`). If it got out, run `agentbell phone regenerate` and subscribe to the new name.
- **What the server can see:** your IP address, the Channel name, the agent's name (like `Claude Code`), what happened (needs input, error, finished), the project folder's name and AgentBell's version. **Never** your code, your prompts, the agent's messages, paths or file contents. Messages go to `ntfy.sh` over HTTPS and stay there for about 12 hours.
- **Leave the project's name out:** `agentbell config set phone.showProject false`.
- **Also when an agent finishes:** `agentbell config set phone.events.done true` (or the tray's item). `phone.events.waiting` and `phone.events.error` turn the other two off.
- **Your own ntfy server:** `agentbell config set phone.server https://ntfy.example.com`, and set the same server in the app.
- **Limits:** the public `ntfy.sh` allows 250 messages a day. AgentBell sends one message per alert, never retries, and Mute and the cooldown apply to the phone too.
- **Nothing is sent while Phone alerts are off.** A phone alert that can't be sent never holds up the sound or the notification; `agentbell doctor` says whether the server can be reached.

</details>

## Update

```sh
agentbell update
```

The same on every system. `agentbell update --check` only says whether a newer release exists. The download is checked before anything is replaced, your hooks keep working, and a running tray restarts on the new version.

**You are told when there is a new version.** While the tray runs, it asks github.com once a day whether a newer release exists. When one does, you get one notification, and the tray menu shows **Update to vX.Y.Z…** until you update. Nothing is installed until you choose it and confirm.

- **What the request sends:** nothing about you, your agents or your projects. GitHub sees your IP address and AgentBell's version, as it does for any download.
- **Turn it off:** `agentbell config set update.check false`, or untick **Settings › Check for updates** in the tray menu.
- Without the tray there is no notice: run `agentbell update --check` when you want to know. A copy built with `go install` is never checked.

To go back to a version without the tray, run `agentbell uninstall --all` with the newer version first, then install the older one and run its `agentbell setup`.

## Uninstall

**macOS and Linux**

```sh
curl -fsSL https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.sh | sh -s -- --uninstall
```

**Windows**, in PowerShell as yourself, not as administrator:

```powershell
$env:AGENTBELL_UNINSTALL=1; irm https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.ps1 | iex
```

It closes the tray and removes its sign-in entry, every hook AgentBell added, its settings and logs, the program, and its PATH entry.

## Agents

| Support | Agents |
|---|---|
| First | Claude Code, Codex, Gemini CLI, Antigravity, GitHub Copilot, OpenCode, Grok Build |
| Next | Qwen Code, Kimi Code, Augment Auggie, Devin, Kiro, Mistral Vibe, Aider, Cline, Amp |
| Anything else | `agentbell run -- <command>` alerts when the command exits |

## Apps and IDEs

AgentBell hears an agent through the agent's own hooks. Most desktop apps and IDE extensions run the same hooks as the terminal program, so `agentbell setup` covers them too, with the same sound, phone alerts and settings. The notification and the tray name the app, for example `Claude Code · my-app in VS Code`.

`agentbell status` lists the apps and IDEs of each agent you have. What we know about each is in [docs/acceptance/apps.md](docs/acceptance/apps.md):

| | Apps and IDEs |
|---|---|
| Run by us | Claude Code in the VS Code extension (Windows) |
| Documented by the vendor, not checked by us yet | Claude desktop app (Code tab, local sessions) and JetBrains plugin · Codex in the ChatGPT desktop app · GitHub Copilot in VS Code · OpenCode Desktop · Grok Build desktop app (formerly Cursor) · Kimi Code Desktop · Augment for VS Code and IntelliJ · Devin Desktop · Kiro IDE · Cline in VS Code |
| Not confirmed | Antigravity App and IDE (the docs say yes, users report no) · Codex IDE extension · Qwen Code and Mistral Vibe outside the terminal |
| Can't be heard | Claude's Cowork and chat · cloud, SSH and WSL sessions of any agent (their hooks run on the other machine) · Copilot in JetBrains and Visual Studio · the Amp apps · Roo Code · Zed |

Two things to do once:

- **Restart the app or IDE** if it was open while you ran `agentbell setup`. Apps load hooks when they start.
- **Codex:** trust the hooks again in the app (Settings › Hooks).

On macOS and Linux a hook names AgentBell by its full path, so an app started from the Dock or a launcher finds it without your shell's PATH. If an app stays silent, `agentbell status` and [the steps in the record](docs/acceptance/apps.md#how-to-run-a-form) show where it stops.

## Troubleshooting

Start with **`agentbell doctor`**: it checks your settings, sound players, notifications, each agent's hooks and the recent log, with a hint for each problem. `agentbell doctor --json` gives the same output to attach to an issue.

<details>
<summary>Example output</summary>

<p align="center">
  <img src="docs/images/doctor.png" alt="agentbell doctor output: settings, sound players, notifications, two agents with their hook installed and one without, the tray and the log" width="720">
</p>

</details>

<details>
<summary><strong>Common fixes</strong></summary>

- **No alert after a turn** (`agentbell status` shows `stale` or "not on PATH"): open a new terminal and restart the agent. If AgentBell moved, run `agentbell setup` again.
- **Codex doesn't run the hook:** Codex asks you to trust a new hook once. Run `/hooks` in Codex and trust AgentBell's.
- **Two sounds for one event:** the agent's own sound is on too. `agentbell status` names the setting to turn off.
- **No sound on Linux:** install `pw-play` (PipeWire), `paplay` (PulseAudio) or `aplay` (ALSA), then run `agentbell test`.
- **No notifications on macOS:** they come from Script Editor. Allow them once in System Settings › Notifications › Script Editor.
- **macOS says the program can't be opened:** a browser download is quarantined by Gatekeeper. Run `xattr -d com.apple.quarantine ./agentbell`, or use the install script.
- **Windows SmartScreen warns about agentbell.exe:** a browser download gets this warning. Choose *More info → Run anyway*, run `Unblock-File .\agentbell.exe`, or use the install script.
- **PowerShell says `$env:…` or `iex` "is not recognized":** the copied command carries hidden characters. Copy it with the copy button of its box above, or type it.
- **PowerShell won't run a downloaded install.ps1:** run `powershell -ExecutionPolicy Bypass -File .\install.ps1`. The `irm … | iex` command is not affected.
- **WSL:** alerts play and show on the Windows desktop.

</details>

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

## FAQ

### How do I get a notification when Claude Code finishes?

[Install AgentBell](#install), then run `agentbell setup` and keep **Claude Code** ticked. AgentBell adds a small hook to Claude Code's settings, and from then on you hear a sound and see a desktop notification each time Claude Code finishes its turn. `agentbell test` lets you hear it right away.

### Can it tell me when Claude Code is waiting for permission or input?

Yes. AgentBell has three alerts, each with its own sound: **done** when the agent finishes, **waiting** when it needs your input or permission, and **error** when it stops on an error. So you can leave a long task running and come back only when it needs you.

### Does it work with Codex, Gemini CLI, GitHub Copilot and other agents?

Yes, AgentBell works with 16 AI coding agents: Claude Code, Codex, Gemini CLI, Antigravity, GitHub Copilot, OpenCode, Grok Build, Qwen Code, Kimi Code, Augment Auggie, Devin, Kiro, Mistral Vibe, Aider, Cline and Amp. `agentbell setup` finds the ones on your machine. For any other tool, `agentbell run -- <command>` alerts you when the command exits.

### Can I get an alert when any long command is done, like a build or tests?

Yes: put `agentbell run --` in front of it, for example `agentbell run -- npm test`. You get the alert when the command exits.

### How do I see which agents are running or waiting for me?

Run `agentbell tray`. A bell in the Windows taskbar, macOS menu bar or Linux panel shows each agent as running, waiting or done. Click it and pick an agent to bring its terminal tab or editor window forward.

### How do I get the alert on my phone?

Install the free **ntfy** app (Android or iPhone), run `agentbell phone`, then tap **+** in the app and type the Channel name it shows. `agentbell phone test` sends a test alert. From then on your phone buzzes when an agent needs your input or stops on an error. More in [Phone alerts](#phone-alerts).

### Does it work in the VS Code terminal and in WSL?

Yes. In VS Code, the tray can bring forward the exact terminal tab or Claude Code session (turn on tray › Settings › VS Code terminal tabs). In WSL, the alerts play and show on the Windows desktop.

### Can I change or mute the sound?

Yes. From the tray menu you can mute for a while, mute one project, give a project its own sound, or pick the default sound. `agentbell test --sound ping` plays one sound so you can choose.

### Does it slow down my agent or send my data anywhere?

No. The hook returns in milliseconds, AgentBell has no telemetry and no account, and it is a single program under 10 MB. One thing leaves your computer: with [Phone alerts](#phone-alerts) on, which they are after a new install, a short message (the agent's name, what happened and the project folder's name, never your code or prompts) goes to the ntfy server when an agent needs you. `agentbell phone off` stops it, and `agentbell config set phone.showProject false` leaves the project's name out. The tray also asks GitHub once a day whether a newer release exists, which sends nothing about you or your work ([Update](#update)); `agentbell config set update.check false` stops that.

### How do I remove it?

`agentbell uninstall` removes exactly the hooks it added. To remove the whole program, see [Uninstall](#uninstall).

## License

[MIT](LICENSE). Contributions are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md).

AgentBell is an independent project. Agent names are trademarks of their owners and are used only to say which tools it works with. The libraries it uses, and their licences, are listed in `THIRD_PARTY_NOTICES.txt` in every release archive.

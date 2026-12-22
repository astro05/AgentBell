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
  <img src="site/images/demo-all.gif" alt="AgentBell demo, two parts side by side. On the desktop: Claude Code asks to allow an edit and a 'needs your input' notification appears, Gemini CLI's build fails and an 'error' notification appears, then the tray menu lists the waiting agent and brings its terminal forward. On the phone: install the ntfy app, run agentbell phone, tap + and type the Channel name, and the phone shows 'Claude Code · my-app: needs your input'." width="100%">
</p>

AgentBell plays a sound and shows a desktop notification when your AI coding agent **finishes**, **needs you**, or **stops on an error**. One small program for Windows, macOS and Linux.

- 🔔 **Three alerts:** `done`, `waiting` and `error`, each with its own sound.
- 🤖 **[16 agents](#agents):** `agentbell setup` finds them and adds a small hook.
- 📍 **[A tray](#tray):** who is running, who waits for you, and one click to go there.
- 📱 **[Your phone too](#phone-alerts):** through the free ntfy app.
- 🪶 **Light and private:** one file under 10 MB, no telemetry, no account. The hook returns in milliseconds.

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
<summary>Where it installs, and options</summary>

The script downloads the right build, checks its checksum and puts `agentbell` on your PATH.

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

1. **Pick your agents.** The installer offers to run `agentbell setup`, which ticks the agents it finds. The first time, it also turns on desktop notifications and the tray, and [phone alerts](#phone-alerts).
2. **Hear it.** `agentbell test` plays the sounds and shows a test notification.
3. **Work as usual.** AgentBell rings when an agent is done or needs you.

<p align="center">
  <img src="docs/images/setup.png" alt="agentbell setup lists the supported agents, with the ones found on this machine ticked" width="720">
</p>

| Command | What it does |
|---|---|
| `agentbell setup` | Pick the agents to alert you about |
| `agentbell test` | Hear the sounds; `--sound ping` plays one |
| `agentbell status` | See what is set up, and what to do next |
| `agentbell doctor` | Find out why something doesn't work |
| `agentbell tray` | Show your agents in the taskbar or menu bar |
| `agentbell phone` | Get the alerts on your phone too |
| `agentbell run -- <command>` | Alert when any other command exits |
| `agentbell help` | Every command and its flags |

## Tray

A bell in the taskbar (Windows), the menu bar (macOS) or the panel (Linux). It shows your agents at a glance: **running** in green, **waiting** for you in amber, **done** in grey.

<p align="center">
  <img src="docs/images/tray-taskbar.png" alt="Windows taskbar showing Agents: 1 running in green, 0 waiting in amber, 1 done in grey, next to the AgentBell bell with a green dot" width="375">
</p>

- **Click it** for a list of your agents, those waiting first. Pick one and **Go to** brings its terminal or editor forward.
- **From the menu:** mute, give a project its own sound, pick the default sound, connect more agents, set up phone alerts, update.
- **It starts by itself.** `agentbell setup` starts it and has it start when you sign in.

<p align="center">
  <img src="docs/images/tray-menu.png" alt="The tray menu: AgentBell · 1 running · 1 waiting; Codex CLI · api-server waiting, Claude Code · my-app running, Gemini CLI · docs-site done; Clear done, Mute, Projects, Settings and Quit" width="494">
</p>

| To | Run |
|---|---|
| Start it | `agentbell tray` |
| Close it | `agentbell tray --stop` |
| Stop it starting at sign-in | `agentbell tray --autostart off` (back with `--autostart on`), or untick *Start with login* in the menu |

<details>
<summary>Where Go to takes you</summary>

| Where the agent runs | Go to brings forward |
|---|---|
| Windows Terminal, classic console (Windows), Terminal.app and iTerm2 (macOS), Konsole (Linux), WezTerm, kitty, tmux | the exact tab or pane |
| VS Code's terminal and Claude Code's VS Code panel, with the helper below | the exact terminal tab or Claude Code session |
| VS Code, Cursor, Windsurf, JetBrains IDEs | the editor window of the project |
| Other terminals on Linux with X11, sway or Hyprland | the terminal window |
| Other terminals on macOS | the app; find the tab yourself |
| GNOME on Wayland | nothing: the system doesn't let programs bring a window forward |

- **VS Code:** turn on tray › Settings › **VS Code terminal tabs**. It adds a small helper extension that picks the right tab. The helper only reads and writes small files in AgentBell's own folder. After an AgentBell update, reload open windows.
- **macOS:** the first Go to into Terminal.app or iTerm2 asks you to allow it (System Settings › Privacy & Security › Automation).
- **Linux:** the panel needs StatusNotifierItem support; on GNOME, the AppIndicator extension.
- **Clicking a notification** goes to its agent on Windows, and on Linux while the tray runs.
- **Taskbar counts on Windows** sit left of the ^ arrow. Turn them off with **Settings › Counts on taskbar**.

</details>

## Phone alerts

Away from your desk? Your phone buzzes when an agent **needs your input or permission**, or **stopped on an error**. It works through the free [ntfy](https://ntfy.sh) app, and a new install has it on. You only connect your phone once.

**From the tray**

1. Install the **ntfy** app on your phone (Android or iPhone).
2. Click the bell, then **Settings › Phone alerts › Channel name…**. A small window shows your name, like `ab-7f3k-9q2x-w4m8`, with a copy button.
3. In the app, tap **+** and type that name.

<p align="center">
  <img src="site/images/phone-ui.gif" alt="How to connect a phone from the tray: click the bell, then Settings, Phone alerts, Channel name…. A small window shows the Channel name with a Copy button. In the ntfy app, tap + and type the name. From then on the phone shows 'Claude Code · my-app: needs your input' when an agent waits." width="560">
</p>

In the same menu, **On** turns phone alerts on or off, and **Also when an agent finishes** adds an alert for finished work.

**From a terminal**

1. Install the **ntfy** app on your phone.
2. Run `agentbell phone`. It shows your **Channel name**.
3. In the app, tap **+** and type that name. Then run `agentbell phone test` and a test alert arrives.

| Command | What it does |
|---|---|
| `agentbell phone` | Show the Channel name and whether phone alerts are on |
| `agentbell phone on` | Turn them on and send a test alert |
| `agentbell phone test` | Send a test alert |
| `agentbell phone off` | Turn them off; the name stays |
| `agentbell phone regenerate` | Make a new Channel name; the old one stops working at once |

**The Channel name works like a password.** Anyone who knows it can read and send your alerts, so keep it to yourself. If it got out, run `agentbell phone regenerate` and subscribe to the new name.

<details>
<summary>What leaves your computer, and settings</summary>

- **What the server can see:** your IP address, the Channel name, the agent's name (like `Claude Code`), what happened (needs input, error, finished), the project folder's name and AgentBell's version. **Never** your code, your prompts, the agent's messages, paths or file contents. Messages go to `ntfy.sh` over HTTPS and stay there for about 12 hours.
- **Nothing is sent while phone alerts are off.** If you had AgentBell before phone alerts existed, they are off until you run `agentbell phone on`.
- **Leave the project's name out:** `agentbell config set phone.showProject false`.
- **Also when an agent finishes:** `agentbell config set phone.events.done true`. `phone.events.waiting` and `phone.events.error` turn the other two off.
- **Your own ntfy server:** `agentbell config set phone.server https://ntfy.example.com`, and set the same server in the app.
- **Limits:** the public `ntfy.sh` allows 250 messages a day. AgentBell sends one message per alert and never retries. Mute and the cooldown apply to the phone too.
- **The name is shown in full** only by `agentbell phone` and the tray's window. Everywhere else it is masked (`ab-7f3k-••••-••••`).

</details>

## Update

```sh
agentbell update
```

**You are told when there is a new version.** While the tray runs, it asks github.com once a day whether a newer release exists. When one does, you get one notification, and the tray menu shows **Update to vX.Y.Z…**. Nothing is installed until you choose it.

- **What the request sends:** nothing about you or your projects. GitHub sees your IP address and AgentBell's version, as for any download.
- **Turn it off:** `agentbell config set update.check false`, or untick **Settings › Check for updates** in the tray menu.
- **Without the tray,** run `agentbell update --check` to see whether a newer release exists.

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

It closes the tray and removes its sign-in entry, every hook AgentBell added, its settings and logs, the program, and its PATH entry. To remove only the hooks, run `agentbell uninstall`.

## Agents

| Support | Agents |
|---|---|
| First | Claude Code, Codex, Gemini CLI, Antigravity, GitHub Copilot, OpenCode, Grok Build |
| Next | Qwen Code, Kimi Code, Augment Auggie, Devin, Kiro, Mistral Vibe, Aider, Cline, Amp |
| Anything else | `agentbell run -- <command>` alerts when the command exits |

## Apps and IDEs

Most desktop apps and IDE extensions run the same hooks as the terminal program, so `agentbell setup` covers them too. The notification names the app, for example `Claude Code · my-app in VS Code`.

- **Restart the app or IDE** if it was open while you ran `agentbell setup`.
- **Codex:** trust the hooks again in the app (Settings › Hooks).
- `agentbell status` lists the apps and IDEs of each agent you have.

<details>
<summary>Which apps work</summary>

What we know about each is in [docs/acceptance/apps.md](docs/acceptance/apps.md).

| | Apps and IDEs |
|---|---|
| Run by us | Claude Code in the VS Code extension (Windows) |
| Documented by the vendor, not checked by us yet | Claude desktop app (Code tab, local sessions) and JetBrains plugin · Codex in the ChatGPT desktop app · GitHub Copilot in VS Code · OpenCode Desktop · Grok Build desktop app (formerly Cursor) · Kimi Code Desktop · Augment for VS Code and IntelliJ · Devin Desktop · Kiro IDE · Cline in VS Code |
| Not confirmed | Antigravity App and IDE (the docs say yes, users report no) · Codex IDE extension · Qwen Code and Mistral Vibe outside the terminal |
| Can't be heard | Claude's Cowork and chat · cloud, SSH and WSL sessions of any agent (their hooks run on the other machine) · Copilot in JetBrains and Visual Studio · the Amp apps · Roo Code · Zed |

If an app stays silent, `agentbell status` and [the steps in the record](docs/acceptance/apps.md#how-to-run-a-form) show where it stops.

</details>

## Troubleshooting

Start with **`agentbell doctor`**. It checks your settings, sound, notifications, each agent's hooks and the recent log, with a hint for each problem. `agentbell doctor --json` gives the same to attach to an issue.

<details>
<summary>Common fixes</summary>

- **No alert after a turn** (`agentbell status` shows `stale` or "not on PATH"): open a new terminal and restart the agent. If AgentBell moved, run `agentbell setup` again.
- **Codex doesn't run the hook:** Codex asks you to trust a new hook once. Run `/hooks` in Codex and trust AgentBell's.
- **Two sounds for one event:** the agent's own sound is on too. `agentbell status` names the setting to turn off.
- **No sound on Linux:** install `pw-play` (PipeWire), `paplay` (PulseAudio) or `aplay` (ALSA), then run `agentbell test`.
- **No notifications on macOS:** they come from Script Editor. Allow them once in System Settings › Notifications › Script Editor.
- **macOS says the program can't be opened:** a browser download is quarantined by Gatekeeper. Run `xattr -d com.apple.quarantine ./agentbell`, or use the install script.
- **Windows SmartScreen warns about agentbell.exe:** choose *More info → Run anyway*, run `Unblock-File .\agentbell.exe`, or use the install script.
- **PowerShell says `$env:…` or `iex` "is not recognized":** the copied command carries hidden characters. Use the copy button of its box above, or type it.
- **PowerShell won't run a downloaded install.ps1:** run `powershell -ExecutionPolicy Bypass -File .\install.ps1`.
- **WSL:** alerts play and show on the Windows desktop.

</details>

## Verify a download

The installers and `agentbell update` always check each archive against `checksums.txt`.

<details>
<summary>Check a release yourself</summary>

Verify its [Sigstore](https://www.sigstore.dev/) signature with [cosign](https://github.com/sigstore/cosign) (replace `v1.2.3` with the release's tag):

```sh
cosign verify-blob checksums.txt --bundle checksums.txt.sigstore.json \
  --certificate-identity "https://github.com/astro05/AgentBell/.github/workflows/release.yml@refs/tags/v1.2.3" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

Each archive also has a build provenance attestation and an SPDX SBOM (`<archive>.sbom.json`):

```sh
gh attestation verify agentbell_linux_amd64.tar.gz --repo astro05/AgentBell
```

</details>

## Platforms

Windows 10 and 11, macOS, and Linux (PipeWire, PulseAudio or ALSA; X11 or Wayland), on x64 and arm64. WSL works too.

## FAQ

### How do I get a notification when Claude Code finishes?

[Install AgentBell](#install), run `agentbell setup` and keep **Claude Code** ticked. From then on you hear a sound and see a notification each time Claude Code finishes its turn.

### Can it tell me when Claude Code is waiting for permission or input?

Yes. There are three alerts, each with its own sound: **done**, **waiting** (it needs your input or permission) and **error**.

### Does it work with Codex, Gemini CLI, GitHub Copilot and other agents?

Yes, with [16 AI coding agents](#agents). For any other tool, `agentbell run -- <command>` alerts you when the command exits, for example `agentbell run -- npm test`.

### How do I get the alert on my phone?

Install the free **ntfy** app, then tap **+** in it and type your Channel name. The tray shows the name under **Settings › Phone alerts › Channel name…**, and so does `agentbell phone`. More in [Phone alerts](#phone-alerts).

### Does it slow down my agent or send my data anywhere?

No. The hook returns in milliseconds, and AgentBell has no telemetry and no account. Two things leave your computer:

- **Phone alerts**, on after a new install: a short message (the agent's name, what happened and the project folder's name, never your code or prompts) goes to the ntfy server when an agent needs you. `agentbell phone off` stops it.
- **The update check:** the tray asks GitHub once a day whether a newer release exists, which sends nothing about you or your work. `agentbell config set update.check false` stops it.

## License

[MIT](LICENSE). Contributions are welcome: see [CONTRIBUTING.md](CONTRIBUTING.md).

AgentBell is an independent project. Agent names are trademarks of their owners and are used only to say which tools it works with. The libraries it uses, and their licences, are listed in `THIRD_PARTY_NOTICES.txt` in every release archive.

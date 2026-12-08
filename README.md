# AgentBell

**Never miss the moment your AI coding agent is done, or waiting for you.**

AgentBell plays a sound, and can show a desktop notification, when an AI coding agent finishes its turn, needs your input or permission, or stops on an error. It is one small program for Windows, macOS and Linux, and works with the agents you already use.

> **Status: in development.** There is no release yet. This README describes what version 1 will do.

## What it does

- **Alerts:** a short sound when an agent is `done`, `waiting` for you, or hits an `error`. A desktop notification saying which agent and why is optional.
- **Works with many agents:** `agentbell setup` finds the agents on your machine and adds a small hook to each one's own settings. `agentbell uninstall` removes exactly what it added and nothing else.
- **Safe with your settings:** it keeps comments and formatting, writes atomically, keeps a backup, and refuses rather than guess when a file can't be read.
- **Never slows your agent:** the hook hands off and returns in milliseconds; the sound plays in the background.
- **Lightweight:** a single file under 10 MB, with no runtime or extra tools to install, and nothing running between alerts.
- **Private:** no telemetry, no accounts. It never uses the network, except for `agentbell update`, and only when you run it.

## Agents (planned for v1)

| Support | Agents |
|---|---|
| First | Claude Code, OpenAI Codex CLI, Gemini CLI, Antigravity CLI, GitHub Copilot CLI, OpenCode, Grok Build (formerly Cursor) |
| Next | Qwen Code, Kimi Code CLI, Augment Auggie, Devin (formerly Windsurf), Kiro, Mistral Vibe, Aider, Cline, Amp |
| Any other command | `agentbell run -- <command>` alerts when the command exits |

Agent names are trademarks of their owners and are used only to say which tools AgentBell works with.

## Install (after the first release)

- macOS / Linux: a one-line shell installer, or Homebrew (`brew install astro05/tap/agentbell`)
- Windows: a one-line PowerShell installer, Scoop, or WinGet

None of them need admin rights. Then run:

```sh
agentbell setup     # pick the agents to alert you about
agentbell test      # hear the sounds
agentbell status    # see what is set up
```

## Platforms

Windows 10/11, macOS, and Linux (PipeWire, PulseAudio or ALSA; X11 or Wayland), on x64 and arm64. WSL works too: alerts appear on the Windows desktop.

## License

[MIT](https://opensource.org/license/mit). The `LICENSE` file is added with the first code.

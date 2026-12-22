# Apps and IDEs: acceptance record

AgentBell hears an agent through the agent's own hooks. Most desktop apps and IDE extensions run the same hooks as the terminal program, so they need no second mechanism. This record says, for each such **Form** and each OS, whether someone ran it, whether only automated tests cover it, or whether nobody has run it yet. The README names a Form as working only when this record has a run for it.

**How to fill it in.** Run one local task in the Form (steps below), and write what you saw, not what you expected: `run`, the date, who, the app's version, and which events were heard (done, waiting, error, running). A Form that stayed silent is written as `run … : nothing heard`, with what the app's hook log shows. Never write a run you did not do.

The three values:

| Value | Meaning |
|---|---|
| `run` | A person finished a task in that Form on that OS and saw the alert, or saw that none came. |
| `tests only` | Automated tests cover AgentBell's side (the hook's text, the mapping, the title, the tray row). Nobody ran the app. |
| `not run` | Nobody ran it and no test stands in for the app. |

## Results

State on 2026-12-22. Machines so far: one Windows 11 PC (build 26300), and Ubuntu 18.04 under WSL for the mechanism only. No macOS machine and no Linux desktop yet.

| Agent | Form | Vendor says it runs the hooks | Windows | macOS | Linux |
|---|---|---|---|---|---|
| Claude Code | VS Code extension | yes | run 2026-12-22 (astro05's PC, extension in VS Code): done heard, the notification and the session name VS Code | not run | not run |
| Claude Code | Claude desktop app, Code tab (local session) | yes | not run to the end: on 2026-12-22 the app's logs showed no AgentBell hook started, cause not found (see *Open*) | not run | not run |
| Claude Code | JetBrains plugin | yes (it runs `claude` in the IDE's terminal) | not run | not run | not run |
| Codex | Codex in the ChatGPT desktop app | yes | not run | not run | not run |
| Codex | IDE extension (VS Code, Cursor, Windsurf) | not stated | not run | not run | not run |
| Gemini CLI | IDE companion (the CLI in the IDE's terminal) | yes | not run | not run | not run |
| Antigravity | Antigravity App and Antigravity IDE | yes in the docs; users report the hooks don't fire | not run to the end: on 2026-12-22 the app's logs showed no hook started | not run | not run |
| GitHub Copilot | Copilot in VS Code (agent hooks, preview) | yes, done and running | not run | not run | not run |
| OpenCode | OpenCode Desktop | yes | not run | not run | not run |
| Grok Build | Grok Build desktop app (formerly Cursor) | yes | not run to the end: on 2026-12-22 the app had loaded AgentBell's `stop` hook, and the logs kept showed no local task ending (one window was a cloud agent, which runs its hooks elsewhere). Start hooks: tests only | not run | not run |
| Kimi Code | Kimi Code Desktop | yes | not run | not run | — |
| Augment Auggie | Augment for VS Code and IntelliJ | yes | not run | not run | not run |
| Devin | Devin Desktop | yes | not run | not run | not run |
| Kiro | Kiro IDE 1.0.182 or later; `kiro-cli acp` | yes | not run | not run | not run |
| Cline | VS Code extension | yes, done only | not run | not run | not run |
| Qwen Code | desktop app, VS Code companion, ACP | not stated | not run | not run | not run |
| Mistral Vibe | VS Code extension, `vibe-acp`, desktop app | not stated | not run | not run | not run |

Forms with no hooks AgentBell can reach, so there is nothing to run: Claude's Cowork and chat; cloud, SSH and WSL sessions of any agent; Copilot in JetBrains and Visual Studio; `cursor-agent acp`; the Amp apps; Roo Code; Zed. `agentbell status` names each with its reason.

### Open

- **Claude desktop app, Code tab, on Windows.** Its documentation says local sessions run the hooks of `~/.claude/settings.json`. On the one PC checked, no AgentBell hook showed in the app's logs. PATH is not the cause there (the user `Path` holds AgentBell's folder). Not yet done: one local task in the Code tab with the app restarted after setup, read against the app's log and AgentBell's log.
- **Antigravity App and IDE.** The same check, to settle whether the hooks fire outside the CLI.
- **Cline's folder on Windows.** The extension's source builds its hooks folder as `<home>\Documents\Cline\Hooks`. AgentBell writes to the Documents folder Windows reports, which differs when Documents is redirected (OneDrive). Nobody has run it with a redirected folder.

## How to run a Form

1. Install the build under test and run `agentbell setup`. Run `agentbell status`: the agent's hook is `installed`, and *Apps and IDEs* lists the Form.
2. Quit the app or IDE completely and start it again, the way you normally do (Start menu, Dock, launcher), not from a terminal. Apps load hooks when they start.
3. For Codex: open the app's Settings › Hooks and trust AgentBell's hooks.
4. Start the tray (`agentbell tray`). In the app, open a **local** project (not a cloud, SSH or WSL session) and give the agent a short task that uses a tool, for example "list the files here and tell me how many there are". Where the app can ask for permission, let it ask once.
5. Write down what happened:

| Check | What a pass looks like |
|---|---|
| Running | While the agent works, the tray's count of running agents goes up and the Card has a row for it. |
| Waiting | When the app asks for permission: the sound and a notification `… : needs your input`. Not every app has this event (`agentbell status` says so). |
| Done | When the turn ends: the sound, and a notification titled `<Agent> · <project> in <app>: finished`, once. |
| The app's name | The notification and the Card row name the app (for example `in Cursor`), not a terminal. |
| Go to | Clicking the Card row brings the app's window forward. |

6. If nothing came: read the app's own log of its hooks (Cursor shows it under Output › Hooks; for the others, the app's log folder) for a line that starts AgentBell, and the last lines of AgentBell's log (`agentbell doctor` names the file). Record which of the four steps was reached: hook loaded, hook started, `notify` logged, alert given.

## The mechanism

What every Form relies on, and how it was checked.

| What | Windows | macOS | Linux |
|---|---|---|---|
| A hook line runs with no `agentbell` on PATH (macOS and Linux write AgentBell's path into the line; Windows keeps the name, and its user `Path` reaches apps) | not needed: by name. Tests: Git Bash, PowerShell 5.1, `cmd` | tests only (CI); not run on a Mac | run 2026-12-22 (Ubuntu 18.04 under WSL): `agentbell setup` with the program in `~/my apps/bin` and on no PATH wrote `'/…/my apps/bin/agentbell' notify …` for Codex and Grok Build; that line, run by `sh` with a PATH without AgentBell's folder, gave the alert. Tests: `sh`, `bash` |
| The app or IDE is named in the notification and on the Card, from the programs above the agent | run 2026-12-22 for VS Code (`claude.exe` under `Code.exe`); tests only for Cursor, Antigravity, the Claude desktop app, Kiro, Windsurf, JetBrains | tests only | tests only |
| Go to brings the app's window forward | tests only | tests only | tests only |
| Grok Build desktop app: `beforeSubmitPrompt` and `preToolUse` report running | tests only (the file `setup` writes was read in a dry run on 2026-12-22) | tests only | tests only |
| An agent installed only as an app is found by the folder of its hook file | tests only | tests only | tests only |

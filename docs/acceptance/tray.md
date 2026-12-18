# The Tray: acceptance record

This is the record of the manual acceptance run of the Tray (`agentbell tray`, REQ-Tray-001): the checks that need a person, a desktop and real agents. Automated tests cover everything else (`go test ./...` and CI on Windows, macOS and Linux).

**How to fill it in.** Run each section on the machines it names, with the release candidate that first holds the Tray. Write what you saw, not what you expected: `pass`, or `fail` with what happened. A failure stops the release until it is fixed and the section is run again. Add the date to every result.

## Machines

| Machine | OS and version | Desktop | Terminals and editors used | AgentBell version (`agentbell version`) | Prepared on |
|---|---|---|---|---|---|
| Windows | Windows 11 … | — | Windows Terminal, VS Code | | |
| macOS | macOS … | — | Terminal.app, iTerm2 | | |
| Linux X11 | Ubuntu … desktop | GNOME on Xorg, AppIndicator extension | GNOME Terminal, Konsole | | |
| Linux Wayland | Ubuntu … desktop | GNOME on Wayland, AppIndicator extension | GNOME Terminal | | |

On each machine: install with the one-line installer of `README.md`, run `agentbell setup` for Claude Code, and run `agentbell tray`. Start Claude Code in two projects, one in each terminal or editor of the table.

## 1. The icon, the Card, Go to, mute and stop — SPEC-Tray-001-AC-22

What to see is in SPEC-Tray-001: G2 for the icon, G3 for the Card, *Go to methods* for the level each row reaches, §4.5 for the idle cost.

| Check | Windows | macOS | Linux X11 | Linux Wayland |
|---|---|---|---|---|
| A second `agentbell tray` says the tray is already running | | | | |
| Idle, no agent working: grey bell, tooltip `AgentBell · no agents running` | | | | |
| A prompt sent in project 1: green bell (Windows: green dot, running count 1), badge 1, the tooltip counts 1 running, within 2 s | | | | |
| A permission asked in project 2: amber bell, the tooltip counts 1 waiting, within 2 s | | | | |
| The menu lists both, waiting first, each with its state dot (Windows, macOS), agent, project and time in its state | | | | |
| Windows 11: the bell shows on the taskbar, not under the ^ arrow, the first time the tray starts; white on a dark taskbar, dark on a light one, following a switch of Windows mode | | | | |
| Windows: `Agents` and the running, waiting and done counts show left of the ^ arrow, at 100 %, 125 % and 150 %; a click opens the menu; they hide with a full-screen video and when many app buttons fill the taskbar, and come back after Explorer restarts | | | | |
| Windows: Settings › Counts on taskbar unticked hides `Agents` and its counts at once, ticked shows them again; the choice holds after the tray restarts; Linux and macOS have no such item | | | | |
| Go to on project 1 (first terminal or editor): the level reached, and the row's hint | | | | |
| Go to on project 2 (second terminal or editor): the level reached, and the row's hint | | | | |
| Windows: two Windows Terminal tabs, the agent's not the active one, and a cmd window Windows handed to Windows Terminal: Go to (row and notification) selects the agent's tab and its title is unchanged after; Claude Code's VS Code panel: Go to brings that VS Code window forward and opens no new one | | | | |
| Windows: a Windows Terminal tab split in two panes, the agent in the pane that isn't active, once with that tab selected and once with another split tab selected: Go to (row and notification) selects the tab and makes the agent's pane the active one; the other split tab keeps its active pane | | | | |
| VS Code: Settings › VS Code terminal tabs ticked; two VS Code windows, an agent in the second terminal tab of the window that isn't in front: Go to (row and notification) brings that window forward with the agent's tab shown, and the row has no "(VS Code window)"; unticked: the extension is gone from VS Code's Extensions view and the hint is back | | | | |
| VS Code: Claude Code in its panel, two sessions open as editor tabs in a window that isn't in front, the other session's tab active: Go to (row and notification) brings that window forward with the agent's session tab active; with Claude Code in the side bar, the side bar shows it; the row has no "(VS Code window)" | | | | |
| Clicking a waiting notification goes to its agent (Windows; Linux: both rows; macOS: not clickable, NG4) | | | | |
| Windows: a click with the tray running is taken by the tray (log: `cmd=tray … outcome=go:…`, no `cmd=go` line) and brings the agent forward within 1 s; with the tray stopped, the click starts `agentbell go -Embedding` (log: `cmd=go … outcome=go:…`) | | | | |
| Projects › project 1 › Mute for 1 hour: no alert from project 1, project 2 still alerts; the tooltip says 1 project muted | | | | |
| Mute › 1 hour, then Mute › Unmute: the tooltip says muted until …, then not | | | | |
| Settings › Default Sound › another sound: `agentbell test` plays it | | | | |
| Settings › Default Sound lists chime, bell, ping, blip, trill, knock and wood; each plays once as it is picked, and becomes the one Alerts play | | | | |
| Idle a minute with 10 Sessions (§4.5): CPU under 1 % of one core, memory under 50 MiB (Task Manager, Activity Monitor, `top`) | | | | |
| `agentbell tray --stop`: the icon goes, and no `agentbell` tray process is left | | | | |
| Date | | | | |

## 2. Running, then waiting, then running again — SPEC-Integrations-001-AC-58

On each machine, in each agent: send a prompt, grant a permission when asked, and let the turn end. Watch the agent's row in the Tray's menu. No alert sounds while the agent is Running (EC-27).

| Agent | Windows | macOS | Linux | Date |
|---|---|---|---|---|
| Claude Code: Running → Waiting → Running → Done, no alert for Running | | | | |
| Codex CLI (trust the new hooks with `/hooks` first): Running → Waiting → Running → Done, no alert for Running | | | | |
| GitHub Copilot CLI: Running → Waiting → Running → Done, no alert for Running | | | | |

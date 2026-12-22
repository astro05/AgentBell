# Phone alerts: acceptance record

This is the record of the manual acceptance run of Phone alerts (`agentbell phone`, REQ-Alert-003): the checks that need a person, a desktop and a phone with the ntfy app. Automated tests cover everything else (`go test ./...` and CI on Windows, macOS and Linux); they never talk to the real `ntfy.sh`.

**How to fill it in.** Run each section on the machines it names, with the release candidate that first holds Phone alerts. Write what you saw, not what you expected: `pass`, or `fail` with what happened. A failure stops the release until it is fixed and the section is run again. Add the date to every result.

## Machines

| Machine | OS and version | Desktop | Dialog program (Linux) | AgentBell version (`agentbell version`) | Phone and ntfy app version | Prepared on |
|---|---|---|---|---|---|---|
| Windows | Windows 11 … | — | — | | | |
| macOS | macOS … | — | — | | | |
| Linux | Ubuntu … desktop | GNOME | zenity | | | |

On each machine: install the release candidate, run `agentbell setup` for Claude Code, and have the tray running (`agentbell tray`). Install the ntfy app on the phone and allow its notifications.

## 1. Turn on, an alert, turn off — SPEC-Alert-002-AC-22

| Check | Windows | macOS | Linux |
|---|---|---|---|
| `agentbell phone` shows a Channel name of the shape `ab-xxxx-xxxx-xxxx`, the three steps, and `Phone alerts are off`; a second run shows the same name | | | |
| The name typed into the ntfy app (tap +) subscribes without an error | | | |
| `agentbell phone on`, answered `y`: the phone shows `AgentBell: test` within a few seconds; answered `y` again, the command ends with `Phone alerts are on.` | | | |
| Claude Code asks for a permission in a project: the phone shows `Claude Code · <project>: needs your input`, with the phone's sound or vibration; the Sound and the Desktop notification came as before, without a delay you can notice | | | |
| Claude Code finishes a turn: nothing on the phone (the default); after `agentbell config set phone.events.done true`, the next finished turn shows `… : finished` | | | |
| `agentbell mute 30m`, then a permission asked: nothing on the phone; `agentbell unmute` | | | |
| `agentbell config set phone.showProject false`: the next alert's title has no project | | | |
| With the network off, a permission asked: the Sound and the Desktop notification come at once; `agentbell doctor` shows `Server reachable` `no: …` as a warning and the Channel name masked | | | |
| `agentbell doctor`, `agentbell config list` and the log file (`agentbell doctor` names it) never show the full Channel name | | | |
| `agentbell phone off`: a permission asked gives nothing on the phone; `agentbell phone` still shows the same name | | | |

## 2. The Tray's window — SPEC-Alert-002-AC-22

| Check | Windows | macOS | Linux |
|---|---|---|---|
| Tray › Settings › Phone alerts has `On` (unchecked), `Also when an agent finishes` and `Channel name…` | | | |
| `On`: a small window opens with the Channel name, the three steps and `A test alert was sent to this name.`; the phone shows the test alert; the menu's `On` is then checked | | | |
| `Copy`: the window says `Copied.`, and pasting into a text editor gives the name | | | |
| `New name…`, answered No: the name stays. Answered Yes: another name shows, with the note to subscribe again; an alert to the old name no longer reaches the phone until the new name is subscribed | | | |
| `Close`, the close box and Esc each close the window; the Tray keeps running | | | |
| The window is readable at 100 % and 150 % display scale (Windows), and in light and dark mode | | | |
| A click on the checked `On` turns Phone alerts off without a window | | | |
| Linux without `zenity` and `kdialog`: `Channel name…` opens a terminal that shows `agentbell phone` and waits for Enter | — | — | |

## 3. Another server

| Check | Result | Date |
|---|---|---|
| `agentbell config set phone.server https://<a self-hosted ntfy>`: `agentbell phone` names the server in step 2, and `agentbell phone test` arrives through it | | |
| `agentbell config unset phone.server` goes back to `https://ntfy.sh` | | |

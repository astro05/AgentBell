# Contributing to AgentBell

Thank you for helping. AgentBell is MIT-licensed; by sending a change you agree to license it under the MIT License.

## Ground rules

- **Original work only.** Write code, text and sounds yourself. Don't copy code, documentation, sound designs, names or identifiers from other projects, including other notification tools. Agent names appear only to say which tools AgentBell works with.
- **Dependencies:** standard library first. A new module must be under MIT, BSD-2-Clause, BSD-3-Clause, Apache-2.0, ISC or the Unlicense; the release fails on anything else (`go run ./tools/notices -out ""` checks it).
- **Small binary:** every release binary stays under 10 MiB (`go run ./tools/checksize <folder>`). Only `internal/update` may use the network.
- **Every Go file** starts with `// SPDX-License-Identifier: MIT`.

## How changes get in

1. For anything larger than a small fix, open an issue first, so we can agree on the approach before you write it.
2. Fork the repository, make your change on a branch of your fork, and open a pull request against `main`.
3. CI builds, lints and tests it on Windows, macOS and Linux. For a first-time contributor, a maintainer starts that run.
4. A maintainer reviews it. Changes to the install scripts, the workflows, the release configuration and `internal/update` always need the code owner's review (`.github/CODEOWNERS`), because they reach users' machines.
5. A maintainer squash-merges it. Only maintainers create releases; a release publishes only after a maintainer approves it.

## Building from source

To install your own build of the latest release with Go:

```sh
go install github.com/astro05/AgentBell/cmd/agentbell@latest
```

`agentbell update` recognises such a copy and tells you to run the same command again to update it. Users install with the install scripts in `README.md`.

## Build and test

You need Go (the version in `go.mod`) and, for the plugin tests, Node.js.

```sh
go build -o bin/agentbell ./cmd/agentbell
go vet ./...
golangci-lint run ./...
go test ./...                # add -race on macOS and Linux
```

CI runs the same on Windows, macOS and Linux, lints the installers (ShellCheck, PSScriptAnalyzer), builds every release target, and builds a release snapshot with GoReleaser that `tools/releasecheck` inspects. Tests are named after what they check; a test of a requirement starts its name with the requirement's tag, like `SPEC-Distribution-001-AC-09`.

Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/): `feat:`, `fix:`, `docs:`, `test:`, `ci:`, `chore:`. `feat` and `fix` commits make up the release notes.

## Adding an Integration

An Integration teaches AgentBell one agent: where the agent keeps its settings, how to add and remove AgentBell's hook there, and how the agent's events map to AgentBell's `done`, `waiting` and `error`. Each one lives in `internal/integrations/<agent>.go` and implements `setup.Integration` (`internal/setup/integration.go`).

1. **Learn the agent's hook mechanism** from its own documentation and by trying it: which file holds hooks on each OS, which events it offers, what it sends on stdin, and whether it needs a one-time step (like Codex's hook trust). Write down the version you checked in a comment at the top of the file.
2. **Write the Integration:**
   - `AgentID` (a short lower-case id used on the command line) and `AgentName` (the product's name).
   - `Tier`: `setup.TierMust` for the agents we test on every release, `setup.TierShould` otherwise.
   - `Detect`: is the agent on this machine (its command on PATH, its settings folder)? Read the machine only through the `setup.System` you are given, never through `os` directly: that keeps it testable.
   - `Install` and `Remove` return file changes (`edit.Change`), never write themselves. Keep the user's own entries, comments and formatting; mark AgentBell's entries so `Remove` takes away exactly those. A file that can't be parsed is `E_PARSE`, never overwritten.
   - `Check`: the hooks' state (`installed`, `absent`, `outdated`, `partial`, `needs-trust` while a one-time step is pending, …). Put what the user must do in the status's notes.
   - `Map`: turn the agent's event (and its payload, if any) into an AgentBell event.
   - `Overlaps` and `OwnNotifications`: other agents whose hooks this one also runs, and the agent's own sound settings that are on, so `status` can warn about double sounds.
   - An agent with no hook mechanism is still listed: `Unsupported` returns the reason, and everything else is empty.
3. **Register it** in `All()` in `internal/integrations/catalogue.go`, in the place you want it to appear in `status` and in the picker.
4. **Test it** in `internal/integrations/<agent>_test.go` with `setuptest.Run`, which runs an Integration against fixture files on a fake machine: no files at all, files with the user's own hooks, broken files, and the files after an install and a remove. Add the agent's real payloads as fixtures for `Map`.
5. **Document it:** add the agent to the *Agents* table in `README.md`, and any one-time step to *Troubleshooting*.

Run `agentbell setup --dry-run` with your build to see the changes it would make on your machine before letting it write them.

## Reporting a problem

Open an issue with what you did, what you expected and what happened, and attach the output of `agentbell doctor --json` (it holds paths and settings, but no secrets; check it before you post it).

A security problem is reported privately instead, as `SECURITY.md` explains.

# AgentBell: acceptance record, install with the two install scripts only

This is the record of the manual acceptance run of the first release that is installed with the two install scripts only (v1.1.0): the checks that need a person, real machines and the published release. Automated tests cover everything else (`go test ./...`, CI on Windows, macOS and Linux, and the `release-smoke` workflow). The 1.0.0 record is `v1.md`.

**How to fill it in.** Run each section on the machines it names, in order. Write what you saw, not what you expected: `pass`, or `fail` with what happened. A failure stops the release until it is fixed and the section is run again. Add the date to every result.

## Machines

Use clean machines (or fresh virtual machines / user accounts). Section 2 also needs a copy of AgentBell 1.0.0 installed with the install script on each one.

| Machine | OS and version | CPU | Prepared on |
|---|---|---|---|
| Windows | Windows 11 … | x64 / arm64 | |
| macOS | macOS … | Apple silicon / Intel | |
| Linux | Ubuntu … desktop | x64 / arm64 | |

## 1. The release — SPEC-Distribution-001-AC-08

After pushing the tag `v1.1.0`:

| Check | Result | Date |
|---|---|---|
| The release run waited for the approval of the environment `release` before its `release` job started; the run's link: | pass: the `release` job started at 10:22 UTC, after astro05 approved the environment `release`; https://github.com/astro05/AgentBell/actions/runs/50025892150 | 2026-12-17 |
| The Release page lists the six archives, `checksums.txt`, `checksums.txt.sigstore.json` and six `.sbom.json` files, and the release notes | pass: 14 files (six archives, six `.sbom.json`, `checksums.txt`, `checksums.txt.sigstore.json`) and the release notes | 2026-12-17 |
| The `release-smoke` workflow run for the tag is green on every job (SPEC-Distribution-001-AC-07); its link: | pass: all 8 jobs green (the macOS install job on its second attempt, after no runner was available); https://github.com/astro05/AgentBell/actions/runs/50033220609 | 2026-12-17 |
| The release run has no Homebrew, Scoop or WinGet step, and no WinGet pull request was opened (the tap `astro05/homebrew-tap`, the bucket `astro05/scoop-bucket` and the fork `astro05/winget-pkgs` were deleted on 2026-12-17) | pass: the `release` job's steps are checkout, setup-go, go-licenses, syft, goreleaser, size gate, cosign, sign, attest and publish; no pull request by astro05 in `microsoft/winget-pkgs` | 2026-12-17 |

## 2. Install, update and uninstall on every system — SPEC-Distribution-001-AC-08

On each machine, in a terminal, with no admin rights:

| Step | Windows | macOS | Linux |
|---|---|---|---|
| With 1.0.0 installed by the script, `agentbell update --yes` prints `Updated agentbell 1.0.0 → 1.1.0.` and `agentbell version` shows 1.1.0 | | | |
| The uninstall command of `README.md` → *Uninstall* removes the program, its PATH line or entry, and the hooks (`agentbell` is no longer found in a new terminal) | | | |
| The install command of `README.md` → *Install* installs 1.1.0 with nothing installed first, and offers to run `agentbell setup` | | | |
| `agentbell test` plays the sounds | | | |

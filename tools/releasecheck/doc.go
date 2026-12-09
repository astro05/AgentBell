// SPDX-License-Identifier: MIT

// Package releasecheck holds the checks of a release build (SPEC-Distribution-001 E1). Its tests
// read .goreleaser.yaml and release.yml everywhere, and, when AGENTBELL_RELEASE_DIST names the
// dist/ folder of `goreleaser release --snapshot --skip=publish,sign`, the archives, binaries,
// checksums, SBOMs, notices and package manifests in it. CI's release-check job runs them so.
package releasecheck

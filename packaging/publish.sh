#!/bin/sh
# SPDX-License-Identifier: MIT
#
# The package channels of a release (SPEC-Distribution-001 D6, D7). release.yml runs it after the
# GitHub release is published; CI runs `scoop-manifest` on its snapshot.
#
#   sh packaging/publish.sh scoop-manifest DIST     add checkver and autoupdate to GoReleaser's Scoop manifest
#   sh packaging/publish.sh formula VERSION DIST    push Formula/agentbell.rb to astro05/homebrew-tap
#   sh packaging/publish.sh scoop VERSION DIST      push bucket/agentbell.json to astro05/scoop-bucket
#   sh packaging/publish.sh winget VERSION DIST     open a pull request from astro05/winget-pkgs to microsoft/winget-pkgs
#
# VERSION has no v. The publishing commands use gh with GH_TOKEN, which release.yml sets to the
# TAP_GITHUB_TOKEN secret: a token that can write to the tap, the bucket and the WinGet fork.
set -eu

download="https://github.com/astro05/AgentBell/releases/download"
tap="astro05/homebrew-tap"
bucket="astro05/scoop-bucket"
fork="astro05/winget-pkgs"
upstream="microsoft/winget-pkgs"

die() {
	echo "publish: $*" >&2
	exit 1
}

# put_file REPO PATH FILE MESSAGE [BRANCH]: create or replace one file through the contents API.
put_file() {
	put_repo="$1"
	put_path="$2"
	put_file="$3"
	put_message="$4"
	put_branch="${5:-}"
	query=""
	if [ -n "$put_branch" ]; then query="?ref=$put_branch"; fi
	sha="$(gh api "repos/$put_repo/contents/$put_path$query" --jq .sha 2>/dev/null || true)"
	content="$(base64 <"$put_file" | tr -d '\n')"
	if [ -n "$sha" ] && [ -n "$put_branch" ]; then
		gh api -X PUT "repos/$put_repo/contents/$put_path" -f message="$put_message" -f content="$content" -f sha="$sha" -f branch="$put_branch" >/dev/null
	elif [ -n "$sha" ]; then
		gh api -X PUT "repos/$put_repo/contents/$put_path" -f message="$put_message" -f content="$content" -f sha="$sha" >/dev/null
	elif [ -n "$put_branch" ]; then
		gh api -X PUT "repos/$put_repo/contents/$put_path" -f message="$put_message" -f content="$content" -f branch="$put_branch" >/dev/null
	else
		gh api -X PUT "repos/$put_repo/contents/$put_path" -f message="$put_message" -f content="$content" >/dev/null
	fi
	echo "publish: $put_repo: $put_path"
}

scoop_manifest() {
	manifest="$1/scoop/bucket/agentbell.json"
	[ -f "$manifest" ] || die "$manifest is missing; run goreleaser first"
	jq --arg dl "$download" '. + {
		checkver: "github",
		autoupdate: {
			architecture: {
				"64bit": {url: ($dl + "/v$version/agentbell_windows_amd64.zip")},
				arm64: {url: ($dl + "/v$version/agentbell_windows_arm64.zip")}
			},
			hash: {url: "$baseurl/checksums.txt"}
		}
	}' "$manifest" >"$manifest.tmp"
	mv "$manifest.tmp" "$manifest"
	echo "publish: $manifest has checkver and autoupdate"
}

formula() {
	mkdir -p "$2/homebrew"
	go run ./tools/formula -version "$1" -checksums "$2/checksums.txt" >"$2/homebrew/agentbell.rb"
	put_file "$tap" Formula/agentbell.rb "$2/homebrew/agentbell.rb" "agentbell $1"
}

scoop() {
	grep -q '"checkver"' "$2/scoop/bucket/agentbell.json" || scoop_manifest "$2"
	put_file "$bucket" bucket/agentbell.json "$2/scoop/bucket/agentbell.json" "agentbell $1"
}

winget() {
	dir="manifests/a/astro05/AgentBell/$1"
	branch="agentbell-$1"
	title="New version: astro05.AgentBell version $1"
	[ -d "$2/winget/$dir" ] || die "$2/winget/$dir is missing; run goreleaser first"
	gh repo sync "$fork" --source "$upstream" --branch master
	if ! gh api "repos/$fork/git/ref/heads/$branch" >/dev/null 2>&1; then
		base="$(gh api "repos/$fork/git/ref/heads/master" --jq .object.sha)"
		gh api -X POST "repos/$fork/git/refs" -f ref="refs/heads/$branch" -f sha="$base" >/dev/null
	fi
	for file in "$2/winget/$dir"/*.yaml; do
		put_file "$fork" "$dir/$(basename "$file")" "$file" "$title" "$branch"
	done
	gh pr create --repo "$upstream" --base master --head "astro05:$branch" --title "$title" \
		--body "AgentBell $1: https://github.com/astro05/AgentBell/releases/tag/v$1"
}

[ $# -ge 2 ] || die "usage: publish.sh scoop-manifest DIST | formula|scoop|winget VERSION DIST"
command="$1"
shift
case "$command" in
scoop-manifest) scoop_manifest "$1" ;;
formula | scoop | winget)
	[ $# -eq 2 ] || die "usage: publish.sh $command VERSION DIST"
	case "$1" in
	v*) die "VERSION has no v: ${1#v}" ;;
	esac
	"$command" "$1" "$2"
	;;
*) die "unknown command: $command" ;;
esac

#!/bin/sh
# SPDX-License-Identifier: MIT
#
# AgentBell installer for macOS and Linux (SPEC-Distribution-001 D8, D10, D11).
#
#   curl -fsSL https://raw.githubusercontent.com/astro05/AgentBell/main/install/install.sh | sh
#
# Options, as flags or, for the piped one-liner, as variables:
#   --version vX.Y.Z    AGENTBELL_VERSION         install that release (default: the latest)
#   --bin-dir DIR       AGENTBELL_BIN_DIR         install into DIR (default: ~/.local/bin)
#   --no-modify-path    AGENTBELL_NO_MODIFY_PATH=1  don't add DIR to PATH; print the line instead
#   --no-setup          AGENTBELL_NO_SETUP=1        don't offer to run 'agentbell setup'
#   --uninstall         AGENTBELL_UNINSTALL=1       remove AgentBell's hooks, files, program and PATH line
#
# It needs no admin rights, checks the download's SHA-256 against the release's checksums.txt,
# and never puts an unchecked file in place. Exit codes: 0 ok, 1 failure, 2 bad option.

set -u

base="${AGENTBELL_DOWNLOAD_BASE:-https://github.com/astro05/AgentBell/releases}"
base="${base%/}"
version="${AGENTBELL_VERSION:-}"
bin_dir="${AGENTBELL_BIN_DIR:-}"
modify_path=1
[ "${AGENTBELL_NO_MODIFY_PATH:-}" = 1 ] && modify_path=0
offer_setup=1
[ "${AGENTBELL_NO_SETUP:-}" = 1 ] && offer_setup=0
uninstall=0
[ "${AGENTBELL_UNINSTALL:-}" = 1 ] && uninstall=1
marker="# added by AgentBell installer"
supported="linux/amd64, linux/arm64, darwin/amd64, darwin/arm64, windows/amd64, windows/arm64"
tmp=""

say() { printf 'agentbell installer: %s\n' "$*" >&2; }
# fail CODE MESSAGE: the message, with its code, and exit 1.
fail() {
	say "$2 ($1)"
	exit 1
}
usage_error() {
	say "$1 (E_USAGE)"
	say "Options: --version vX.Y.Z, --bin-dir DIR, --no-modify-path, --no-setup, --uninstall"
	exit 2
}
# shellcheck disable=SC2317,SC2329 # called by the traps below
cleanup() {
	if [ -n "$tmp" ]; then rm -rf "$tmp"; fi
}
trap cleanup EXIT
trap 'cleanup; exit 130' INT
trap 'cleanup; exit 143' TERM HUP

while [ $# -gt 0 ]; do
	case "$1" in
	--version)
		[ $# -ge 2 ] || usage_error "--version needs a release tag, like v1.2.3"
		version="$2"
		shift 2
		;;
	--version=*)
		version="${1#*=}"
		shift
		;;
	--bin-dir)
		[ $# -ge 2 ] || usage_error "--bin-dir needs a folder"
		bin_dir="$2"
		shift 2
		;;
	--bin-dir=*)
		bin_dir="${1#*=}"
		shift
		;;
	--no-modify-path)
		modify_path=0
		shift
		;;
	--no-setup)
		offer_setup=0
		shift
		;;
	--uninstall)
		uninstall=1
		shift
		;;
	-h | --help)
		sed -n '3,17p' "$0" 2>/dev/null | sed 's/^# \{0,1\}//'
		exit 0
		;;
	*) usage_error "unknown option: $1" ;;
	esac
done

case "$version" in
"") ;;
v[0-9]*.[0-9]*.[0-9]*) ;;
*) usage_error "--version $version is not a release tag like v1.2.3" ;;
esac
[ -n "$bin_dir" ] || bin_dir="${HOME}/.local/bin"
bin="$bin_dir/agentbell"

# The start-up file of the user's shell, and the line that puts bin_dir on PATH in it.
shell_name="$(basename "${SHELL:-sh}")"
case "$shell_name" in
bash) rc_file="$HOME/.bashrc" ;;
zsh) rc_file="$HOME/.zshrc" ;;
fish) rc_file="$HOME/.config/fish/conf.d/agentbell.fish" ;;
*) rc_file="$HOME/.profile" ;;
esac
quoted="$(printf '%s' "$bin_dir" | sed 's/[\\"$`]/\\&/g')"
if [ "$shell_name" = fish ]; then
	path_line="fish_add_path \"$quoted\""
else
	path_line="export PATH=\"$quoted:\$PATH\""
fi

# remove_marked FILE: removes the installer's marked line from FILE, keeping everything else.
remove_marked() {
	[ -f "$1" ] || return 0
	grep -qF "$marker" "$1" || return 0
	kept="$(mktemp "${TMPDIR:-/tmp}/agentbell-rc.XXXXXX")" || return 1
	grep -vF "$marker" "$1" >"$kept"
	cat "$kept" >"$1" # rewrites the file in place: its owner and mode stay
	rm -f "$kept"
}

if [ "$uninstall" = 1 ]; then
	if [ -x "$bin" ]; then
		"$bin" uninstall --all --purge --yes || say "'agentbell uninstall' failed; the program is removed anyway"
	fi
	rm -f "$bin" || fail E_PERMISSION "can't remove $bin"
	for f in "$HOME/.bashrc" "$HOME/.zshrc" "$HOME/.profile"; do
		remove_marked "$f"
	done
	fish_file="$HOME/.config/fish/conf.d/agentbell.fish"
	if [ -f "$fish_file" ] && grep -qF "$marker" "$fish_file"; then
		rm -f "$fish_file"
	fi
	printf 'AgentBell removed from %s\n' "$bin_dir"
	exit 0
fi

# The platform (EC-02: a Mac in a Rosetta shell gets the arm64 build).
os="$(uname -s 2>/dev/null)"
arch="$(uname -m 2>/dev/null)"
case "$os" in
Linux) os=linux ;;
Darwin) os=darwin ;;
*) fail E_UNSUPPORTED_PLATFORM "this is $os/$arch; AgentBell runs on $supported" ;;
esac
case "$arch" in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) fail E_UNSUPPORTED_PLATFORM "this is $os/$arch; AgentBell runs on $supported" ;;
esac
if [ "$os" = darwin ] && [ "$arch" = amd64 ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null)" = 1 ]; then
	arch=arm64
fi
asset="agentbell_${os}_${arch}.tar.gz"

# The tools: a downloader, and something that computes SHA-256.
if command -v curl >/dev/null 2>&1; then
	downloader=curl
elif command -v wget >/dev/null 2>&1; then
	downloader=wget
else
	fail E_NO_DOWNLOADER "neither curl nor wget is installed; install one of them and run this again"
fi
if command -v sha256sum >/dev/null 2>&1; then
	hasher=sha256sum
elif command -v shasum >/dev/null 2>&1; then
	hasher=shasum
elif command -v openssl >/dev/null 2>&1; then
	hasher=openssl
else
	fail E_NO_SHA256_TOOL "none of sha256sum, shasum and openssl is installed: the download can't be checked, so nothing was installed"
fi

sha256() {
	case "$hasher" in
	sha256sum) sha256sum "$1" | awk '{print $1}' ;;
	shasum) shasum -a 256 "$1" | awk '{print $1}' ;;
	openssl) openssl dgst -sha256 "$1" | awk '{print $NF}' ;;
	esac
}

# download URL FILE
download() {
	case "$downloader" in
	curl)
		status="$(curl -sSL --connect-timeout 10 --max-time 120 -w '%{http_code}' -o "$2" "$1")" || fail E_NETWORK "can't download $1"
		;;
	wget)
		status=200
		if ! wget -q -S -T 60 -O "$2" "$1" 2>"$tmp/wget.log"; then
			if grep -q 'HTTP/[0-9.]* 404' "$tmp/wget.log"; then
				status=404
			else
				fail E_NETWORK "can't download $1"
			fi
		fi
		;;
	esac
	case "$status" in
	200) ;;
	404) fail E_RELEASE_NOT_FOUND "there is no ${version:-latest} release with $(basename "$1") ($1)" ;;
	*) fail E_NETWORK "$1 answered HTTP $status" ;;
	esac
}

if [ -n "$version" ]; then
	url="$base/download/$version"
else
	url="$base/latest/download"
fi

tmp="$(mktemp -d "${TMPDIR:-/tmp}/agentbell-install.XXXXXX")" || fail E_PERMISSION "can't make a temporary folder"
say "downloading $asset"
download "$url/$asset" "$tmp/$asset"
download "$url/checksums.txt" "$tmp/checksums.txt"

expected="$(awk -v a="$asset" '$2 == a || $2 == "*" a { print $1; exit }' "$tmp/checksums.txt" | tr 'A-F' 'a-f')"
[ -n "$expected" ] || fail E_CHECKSUM "checksums.txt has no line for $asset; nothing was installed"
actual="$(sha256 "$tmp/$asset" | tr 'A-F' 'a-f')"
[ "$actual" = "$expected" ] || fail E_CHECKSUM "$asset has SHA-256 $actual, but checksums.txt says $expected; nothing was installed"

if ! { mkdir "$tmp/x" && tar -xzf "$tmp/$asset" -C "$tmp/x" agentbell 2>/dev/null && [ -f "$tmp/x/agentbell" ]; }; then
	fail E_ARCHIVE "$asset is damaged or holds no agentbell"
fi
chmod 0755 "$tmp/x/agentbell"
installed="${version#v}"
if [ -z "$installed" ]; then
	# "agentbell 1.2.3 (commit, date, os/arch)": the release that "latest" was.
	installed="$("$tmp/x/agentbell" version 2>/dev/null | awk '{print $2; exit}')"
	[ -n "$installed" ] || fail E_ARCHIVE "the downloaded agentbell doesn't run here"
fi

# Into place last: a copy in the same folder, then a rename over the old one, which works while
# the old one runs (EC-05).
mkdir -p "$bin_dir" || fail E_PERMISSION "can't make $bin_dir"
if ! { cp "$tmp/x/agentbell" "$bin_dir/.agentbell.new.$$" && chmod 0755 "$bin_dir/.agentbell.new.$$"; }; then
	fail E_PERMISSION "can't write to $bin_dir"
fi
mv -f "$bin_dir/.agentbell.new.$$" "$bin" || {
	rm -f "$bin_dir/.agentbell.new.$$"
	fail E_PERMISSION "can't put agentbell in $bin_dir"
}

case ":${PATH}:" in
*":$bin_dir:"*) ;;
*)
	if [ "$modify_path" = 0 ]; then
		say "$bin_dir is not on PATH; add it with this line in your shell's start-up file: $path_line"
	elif [ -f "$rc_file" ] && grep -qF "$marker" "$rc_file"; then
		say "$bin_dir is added to PATH in $rc_file; open a new terminal to use agentbell"
	else
		mkdir -p "$(dirname "$rc_file")"
		# A file that doesn't end in a line break gets one first, so the line is a line of its own.
		if [ -s "$rc_file" ] && [ -n "$(tail -c 1 "$rc_file")" ]; then
			printf '\n' >>"$rc_file"
		fi
		printf '%s %s\n' "$path_line" "$marker" >>"$rc_file"
		say "added $bin_dir to PATH in $rc_file; open a new terminal, or run: $path_line"
	fi
	;;
esac

printf 'AgentBell %s installed to %s\n' "$installed" "$bin"

# The setup offer: stdin is this script when it is piped into sh, so the answer comes from the
# terminal itself (EC-01).
if [ "$offer_setup" = 1 ]; then
	if (: </dev/tty >/dev/tty) 2>/dev/null; then
		printf 'Set up AgentBell for your agents now? [Y/n] ' >/dev/tty
		answer=""
		read -r answer </dev/tty || answer=n
		case "$answer" in
		"" | y | Y | yes | Yes | YES) "$bin" setup </dev/tty >/dev/tty 2>&1 || true ;;
		*) say "Run: agentbell setup" ;;
		esac
	else
		say "Run: agentbell setup"
	fi
fi
exit 0

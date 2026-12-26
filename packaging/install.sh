#!/bin/sh
# Installs webb's program from its releases on GitHub, or updates it:
#
#   curl -fsSL https://github.com/gotry-io/webb/releases/latest/download/install.sh | sh
#
# WEBB_INSTALL_DIR  where to put it, ~/.local/bin unless said otherwise
# WEBB_VERSION      which version, such as 0.1.0, the latest unless said otherwise
#
# It downloads one archive and the release's checksums, compares, and writes one file.
set -eu

fail() {
	echo "webb was not installed: $1" >&2
	exit 1
}

download() {
	curl --proto '=https' --tlsv1.2 -fsSL "$1" -o "$2" || fail "$1 could not be downloaded"
}

sha256() {
	if command -v sha256sum > /dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d ' ' -f 1
}

# All of it is a function, so that a download that breaks off runs nothing.
main() {
	case $(uname -s) in
		Linux) system=linux ;;
		Darwin) system=darwin ;;
		*) fail "there is no build for $(uname -s)" ;;
	esac
	case $(uname -m) in
		x86_64 | amd64) machine=amd64 ;;
		aarch64 | arm64) machine=arm64 ;;
		*) fail "there is no build for $(uname -m)" ;;
	esac
	archive=webb-$system-$machine.tar.gz
	releases=https://github.com/gotry-io/webb/releases
	if [ "${WEBB_VERSION:-}" ]; then
		from=$releases/download/v${WEBB_VERSION#v}
	else
		from=$releases/latest/download
	fi
	into=${WEBB_INSTALL_DIR:-$HOME/.local/bin}

	work=$(mktemp -d)
	trap 'rm -rf "$work"' EXIT
	download "$from/$archive" "$work/$archive"
	download "$from/SHA256SUMS" "$work/SHA256SUMS"
	expected=$(awk -v name="$archive" '$2 == name { print $1 }' "$work/SHA256SUMS")
	[ "$expected" ] || fail "the release has no checksum for $archive"
	[ "$(sha256 "$work/$archive")" = "$expected" ] || fail "$archive does not match its checksum"
	tar -xzf "$work/$archive" -C "$work" webb

	mkdir -p "$into" || fail "$into cannot be made; name another directory in WEBB_INSTALL_DIR"
	# Written beside the old one and renamed, so that a server that runs is not disturbed.
	cp "$work/webb" "$into/.webb.new" || fail "$into cannot be written; name another directory in WEBB_INSTALL_DIR"
	mv -f "$into/.webb.new" "$into/webb"

	echo "$("$into/webb" version) is installed in $into"
	case :$PATH: in
		*":$into:"*) ;;
		*) echo "Add $into to your PATH to run it as webb." ;;
	esac
}

main

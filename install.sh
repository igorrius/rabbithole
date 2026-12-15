#!/bin/sh
# Installs (or updates) rabbithole from GitHub releases:
#   curl -fsSL https://raw.githubusercontent.com/igorrius/rabbithole/main/install.sh | sh
# Environment:
#   RABBITHOLE_INSTALL_DIR   where to put the binary (default: ~/.local/bin)
#   RABBITHOLE_VERSION       release to install, e.g. v0.1.0 (default: latest)
#   RABBITHOLE_RELEASES_URL  releases URL, for mirrors and tests
set -eu

fail() {
	echo "rabbithole: $*" >&2
	exit 1
}

need() {
	command -v "$1" >/dev/null 2>&1 || fail "$1 is required"
}

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d' ' -f1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d' ' -f1
	else
		fail "sha256sum or shasum is required"
	fi
}

# Everything runs from main so that a truncated download executes nothing.
main() {
	need curl
	need tar
	releases="${RABBITHOLE_RELEASES_URL:-https://github.com/igorrius/rabbithole/releases}"
	dir="${RABBITHOLE_INSTALL_DIR:-$HOME/.local/bin}"
	version="${RABBITHOLE_VERSION:-}"

	case "$(uname -s)" in
	Linux) os=linux ;;
	Darwin) os=darwin ;;
	*) fail "unsupported OS $(uname -s); see the README to build from source" ;;
	esac
	case "$(uname -m)" in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) fail "unsupported architecture $(uname -m); see the README to build from source" ;;
	esac

	if [ -z "$version" ]; then
		latest="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "$releases/latest")" ||
			fail "could not look up the latest release"
		case "$latest" in
		*/tag/v*) version="${latest##*/}" ;;
		*) fail "no release has been published yet" ;;
		esac
	fi

	archive="rabbithole_${os}_${arch}.tar.gz"
	mkdir -p "$dir"
	# The temp dir sits next to the target so the final mv is an atomic rename.
	tmp="$(mktemp -d "$dir/.rabbithole-install.XXXXXX")"
	trap 'rm -rf "$tmp"' EXIT
	trap 'exit 1' HUP INT TERM

	echo "Downloading rabbithole $version ($os/$arch)"
	curl -fsSL -o "$tmp/checksums.txt" "$releases/download/$version/checksums.txt" ||
		fail "could not download checksums for $version"
	curl -fsSL -o "$tmp/$archive" "$releases/download/$version/$archive" ||
		fail "could not download $archive"

	want="$(awk -v name="$archive" '$2 == name { print $1 }' "$tmp/checksums.txt")"
	got="$(sha256 "$tmp/$archive")"
	[ -n "$want" ] && [ "$want" = "$got" ] || fail "checksum mismatch for $archive, nothing was installed"

	tar -xzf "$tmp/$archive" -C "$tmp" rabbithole
	chmod 755 "$tmp/rabbithole"
	mv -f "$tmp/rabbithole" "$dir/rabbithole"
	echo "Installed $("$dir/rabbithole" --version) to $dir/rabbithole"

	command -v git >/dev/null 2>&1 || echo "Note: rabbithole needs git at run time, and it was not found."
	case ":$PATH:" in
	*":$dir:"*) ;;
	*)
		echo "Note: $dir is not in your PATH. Add this line to your shell profile:"
		echo "  export PATH=\"$dir:\$PATH\""
		;;
	esac
}

main

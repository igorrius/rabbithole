#!/bin/sh
# Builds release archives and checksums.txt into bin/dist. Needs web/dist to be built.
set -eu
cd "$(dirname "$0")/.."

version="${1:-}"
if ! printf '%s\n' "$version" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$'; then
	echo "usage: scripts/dist.sh vMAJOR.MINOR.PATCH" >&2
	exit 1
fi
if [ ! -f web/dist/index.html ]; then
	echo "web/dist is empty; run make web first" >&2
	exit 1
fi

out=bin/dist
rm -rf "$out"
mkdir -p "$out"
for platform in ${PLATFORMS:-linux/amd64 linux/arm64 darwin/amd64 darwin/arm64}; do
	os="${platform%/*}" arch="${platform#*/}"
	echo "building $os/$arch"
	CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
		-ldflags "-s -w -X main.version=$version" -o "$out/rabbithole" ./cmd/rabbithole
	cp LICENSE NOTICE "$out/"
	tar -czf "$out/rabbithole_${os}_${arch}.tar.gz" -C "$out" rabbithole LICENSE NOTICE
	rm "$out/rabbithole" "$out/LICENSE" "$out/NOTICE"
done
cd "$out"
sha256sum rabbithole_*.tar.gz >checksums.txt
cat checksums.txt

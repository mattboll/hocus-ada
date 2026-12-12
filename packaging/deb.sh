#!/bin/sh
# Builds the Debian package of the engine, the Slack door and the desktop window:
#
#	packaging/deb.sh 0.1.0    → dist/assistant_0.1.0_amd64.deb
#
# The version is the one `assistant version` and the window's tray menu give. The window needs the
# graphics libraries it builds against (README, "Build from source").
set -eu
version=${1:-}
case $version in
[0-9]*) ;;
*) echo "usage: packaging/deb.sh <version>, as 0.1.0" >&2; exit 2 ;;
esac
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
rm -rf dist
mkdir -p dist/bin
flags="-X main.version=$version"
go build -trimpath -ldflags "$flags" -o dist/bin/ ./cmd/assistant ./cmd/assistant-door-slack
(cd doors/desktop/assistant-door-desktop && go build -trimpath -ldflags "$flags" -o "$root/dist/bin/assistant-door-desktop" .)
VERSION=$version go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.0 package \
	--config packaging/nfpm.yaml --packager deb --target dist/

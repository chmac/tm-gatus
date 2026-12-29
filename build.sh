#!/bin/sh
# Builds dist/<arch>/tm-gatus for arm64 and amd64 (macOS), stamped with the git
# version. On macOS it also copies the binary for this machine to ./tm-gatus.
# Use GO="pkgx go" ./build.sh to build through pkgx.
#
# cgo is not needed: on macOS Go's net package calls the system resolver
# (getaddrinfo) even with CGO_ENABLED=0, so .local/mDNS names and split DNS work,
# and the build can run on any OS.
set -eu
cd "$(dirname "$0")"

GO=${GO:-go}
version=$(git describe --tags --always --dirty)

rm -rf dist
for arch in arm64 amd64; do
	CGO_ENABLED=0 GOOS=darwin GOARCH=$arch $GO build -trimpath \
		-ldflags "-X main.version=$version" -o "dist/$arch/tm-gatus" .
done

if [ "$(uname -s)" = Darwin ]; then
	cp "dist/$($GO env GOARCH)/tm-gatus" tm-gatus
	./tm-gatus --version
fi

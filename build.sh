#!/bin/sh
# Builds a universal (arm64 + amd64) ./tm-gatus stamped with the git version.
# Use GO="pkgx go" ./build.sh to build through pkgx.
set -eu
cd "$(dirname "$0")"

GO=${GO:-go}
version=$(git describe --tags --always --dirty)

for arch in arm64 amd64; do
	GOARCH=$arch $GO build -ldflags "-X main.version=$version" -o "tm-gatus-$arch" .
done
lipo -create -output tm-gatus tm-gatus-arm64 tm-gatus-amd64
rm tm-gatus-arm64 tm-gatus-amd64

./tm-gatus --version

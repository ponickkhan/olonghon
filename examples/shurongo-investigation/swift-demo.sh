#!/bin/sh
# Build outside the host application. Only ad-hoc signatures are used.
set -eu
cd "$(dirname "$0")/../.."
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
for arch in arm64 x86_64; do
    goarch=$arch
    if [ "$arch" = x86_64 ]; then goarch=amd64; fi
    GOOS=darwin GOARCH="$goarch" CGO_ENABLED=0 go build -o "$out/helper-$arch" ./examples/shurongo-investigation/helper
    swiftc -target "$arch-apple-macosx14.0" examples/shurongo-investigation/SwiftHost.swift -o "$out/host-$arch"
done
for name in host helper; do
    lipo -create "$out/$name-arm64" "$out/$name-x86_64" -output "$out/$name"
    codesign --force --sign - "$out/$name"
    codesign --verify --strict "$out/$name"
    lipo -archs "$out/$name"
done
"$out/host" "$out/helper"
if [ "${TEST_ROSETTA:-0}" = 1 ]; then
    arch -x86_64 "$out/host" "$out/helper-x86_64"
fi

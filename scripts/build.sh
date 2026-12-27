#!/bin/sh
# Builds the Mac download in dist/. Works on any computer with Go.
#
#   scripts/build.sh 0.1.0
set -eu
cd "$(dirname "$0")/.."
version=${1:?name a version, such as 0.1.0}
mkdir -p dist
name="omlxtop_${version}_darwin_arm64"
mkdir -p "dist/$name"
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$version" -o "dist/$name/omlxtop" .
cp README.md LICENSE THIRD_PARTY_LICENSES.txt "dist/$name/"
cd dist
zip -qr "$name.zip" "$name"
ls -l "$name.zip"

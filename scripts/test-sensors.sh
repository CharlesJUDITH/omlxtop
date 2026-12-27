#!/bin/sh
# Tests the Mac sensor calls on Linux, against a stand-in for macOS's libraries.
set -eu
cd "$(dirname "$0")/.."
dir=$(mktemp -d)
trap 'rm -r "$dir"' EXIT
cc -shared -fPIC -Wall -o "$dir/applestub.so" internal/mac/testdata/applestub.c
APPLESTUB="$dir/applestub.so" CGO_ENABLED=0 go test -count=1 -tags applestub ./internal/mac/ "$@"

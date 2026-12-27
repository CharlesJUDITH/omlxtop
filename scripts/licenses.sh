#!/bin/sh
# Collects the licenses of everything that ends up in the Mac program.
set -eu
cd "$(dirname "$0")/.."
{
	echo "omlxtop contains the following open source packages."
	GOOS=darwin GOARCH=arm64 go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' . | sort -u |
		while read -r path version dir; do
			printf '\n\n======== %s %s ========\n\n' "$path" "$version"
			found=
			for f in "$dir"/LICENSE* "$dir"/LICENCE* "$dir"/COPYING* "$dir"/NOTICE*; do
				[ -f "$f" ] && cat "$f" && found=1
			done
			[ -n "$found" ] || { echo "no license file in $path" >&2; exit 1; }
		done
	printf '\n\n======== The Go standard library ========\n\n'
	cat "$(go env GOROOT)/LICENSE"
} >THIRD_PARTY_LICENSES.txt
grep '^======== ' THIRD_PARTY_LICENSES.txt

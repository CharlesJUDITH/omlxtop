#!/bin/sh
# Makes what Homebrew needs for a release, after GoReleaser: the formula
# dist/omlxtop.rb and a bottle, which is a package that is ready to use. Without
# the bottle, Homebrew asks people to install Apple's developer tools first.
#
#   scripts/brew.sh 0.1.0
#
# RELEASE_URL names another place for the downloads, to try it before a release.
set -eu
cd "$(dirname "$0")/.."
version=${1:?name a version, such as 0.1.0}
url=${RELEASE_URL:-https://github.com/CharlesJUDITH/omlxtop/releases/download/v$version}
name="omlxtop_${version}_darwin_arm64"
bottle="omlxtop-$version.all.bottle.tar.gz"
sum() { shasum -a 256 "$1" | cut -d' ' -f1; }

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
keg="$work/omlxtop/$version"
mkdir -p "$keg/bin" "$keg/share/doc/omlxtop"
unzip -q "dist/$name.zip" -d "$work" # from the zip, so that it's signed when the zip is
cp "$work/$name/omlxtop" "$keg/bin/"
cp "$work/$name/LICENSE" "$keg/"
cp "$work/$name/README.md" "$work/$name/THIRD_PARTY_LICENSES.txt" "$keg/share/doc/omlxtop/"
COPYFILE_DISABLE=1 tar -czf "dist/$bottle" -C "$work" omlxtop

cat >dist/omlxtop.rb <<END
class Omlxtop < Formula
  desc "See live what oMLX is doing on your Mac"
  homepage "https://github.com/CharlesJUDITH/omlxtop"
  url "$url/$name.zip"
  version "$version"
  sha256 "$(sum "dist/$name.zip")"
  license "MIT"

  bottle do
    root_url "$url"
    sha256 cellar: :any_skip_relocation, all: "$(sum "dist/$bottle")"
  end

  depends_on arch: :arm64
  depends_on :macos

  def install
    bin.install "omlxtop"
    doc.install "README.md", "THIRD_PARTY_LICENSES.txt"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/omlxtop --version")
    assert_match "SAMPLE DATA", shell_output("#{bin}/omlxtop demo --once --dark")
  end
end
END
ls -l "dist/$bottle" dist/omlxtop.rb

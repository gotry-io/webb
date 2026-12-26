#!/bin/sh
# Makes everything a release offers for download in dist/, for the version given, such
# as 0.1.0. It runs in the Dockerfile's builder, so that the same commit gives the same
# files on every machine.
set -eu
cd "$(dirname "$0")/.."
version=$1
[ "$version" ] || { echo "say which version, as in 0.1.0" >&2; exit 2; }

mkdir -p dist
packaging/licenses.sh > LICENSES.txt
for platform in linux-amd64 linux-arm64 darwin-amd64 darwin-arm64; do
	GOOS=${platform%-*} GOARCH=${platform#*-} make build VERSION="$version"
	tar --create --owner=0 --group=0 --numeric-owner --mode=u=rwX,go=rX --mtime=@0 \
		webb LICENSE LICENSES.txt README.md | gzip -9n > "dist/webb-$platform.tar.gz"
done
cp packaging/install.sh packaging/compose.yaml packaging/seccomp.json packaging/webb.service dist/
cd dist
sha256sum -- * > SHA256SUMS

# The formula for Homebrew names the archives by their checksums.
sum() { sha256sum "webb-$1.tar.gz" | cut -d ' ' -f 1; }
sed -e "s/@VERSION@/$version/" \
	-e "s/@DARWIN_AMD64@/$(sum darwin-amd64)/" -e "s/@DARWIN_ARM64@/$(sum darwin-arm64)/" \
	-e "s/@LINUX_AMD64@/$(sum linux-amd64)/" -e "s/@LINUX_ARM64@/$(sum linux-arm64)/" \
	../packaging/webb.rb > webb.rb
sha256sum webb.rb >> SHA256SUMS

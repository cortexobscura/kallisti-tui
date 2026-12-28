#!/bin/sh
# build one archive for the current system from a clean checkout.
# usage: release-build.sh PLATFORM, for example linux-x86_64-musl.
set -eu
platform=$1
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# fail instead of building without voice or without the version stamp.
export CGO_ENABLED=1
go build -trimpath -buildvcs=true -ldflags='-s -w' -o "$work/kallisti-tui" ./cmd/kallisti-tui
version=$("$work/kallisti-tui" --version | awk 'NR == 1 { print $2 }')
case $version in
v*+dirty | '(devel)' | '')
	echo "refused: version is '$version', build from a clean checkout" >&2
	exit 1
	;;
esac

name=kallisti-tui-$version-$platform
mkdir -p "$work/$name/licenses/go" dist/release
mv "$work/kallisti-tui" "$work/$name/"
cp LICENSE README.md "$work/$name/"

# the licenses of compiled-in modules require their text next to the binary.
cp "$(go env GOROOT)/LICENSE" "$work/$name/licenses/go/"
go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./cmd/kallisti-tui |
	sort -u >"$work/modules"
# a compiled-in package can carry its own license below the module root.
go list -deps -f '{{if .Module}}{{if not .Module.Main}}{{.ImportPath}} {{.Dir}}{{end}}{{end}}' ./cmd/kallisti-tui |
	sort -u "$work/modules" - >"$work/packages"
while read -r path dir; do
	mkdir -p "$work/$name/licenses/$path"
	find "$dir" -maxdepth 1 -type f \( -iname 'licen[cs]e*' -o -iname 'copying*' -o -iname 'notice*' -o -iname 'patents*' \) \
		-exec cp {} "$work/$name/licenses/$path/" \;
done <"$work/packages"
while read -r module _; do
	if [ -z "$(find "$work/$name/licenses/$module" -maxdepth 1 -type f)" ]; then
		echo "refused: no license file in $module" >&2
		exit 1
	fi
done <"$work/modules"
find "$work/$name/licenses" -type d -empty -delete

# keep macos tar from adding ._ files.
COPYFILE_DISABLE=1 tar -C "$work" -czf "dist/release/$name.tar.gz" "$name"
echo "built $name.tar.gz"

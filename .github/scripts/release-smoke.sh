#!/bin/sh
# verify, unpack and start a release archive the way a user would.
# run it from the repository root.
# usage: release-smoke.sh DIR PLATFORM COMMIT present|absent
# the last argument says whether this system has libopus.
set -eu
dir=$1 platform=$2 commit=$3 opus=$4
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

set -- "$dir"/kallisti-tui-*-"$platform".tar.gz
if [ "$#" -ne 1 ] || [ ! -f "$1" ]; then
	echo "expected one $platform archive in $dir" >&2
	exit 1
fi
archive=${1##*/}
(
	cd "$dir"
	grep -F "  $archive" SHA256SUMS >"$work/sum"
	if command -v sha256sum >/dev/null; then sha256sum -c "$work/sum"; else shasum -a 256 -c "$work/sum"; fi
)
tar -C "$work" -xzf "$dir/$archive"
name=${archive%.tar.gz}

# the project's own license, and the notices of what is compiled in.
# archlinux:base has no cmp.
[ "$(cat LICENSE)" = "$(cat "$work/$name/LICENSE")" ] || { echo "LICENSE is missing or differs" >&2 && exit 1; }
set -- go github.com/gen2brain/malgo github.com/ebitengine/purego github.com/zalando/go-keyring
case $platform in
macos-*) set -- "$@" github.com/zalando/go-keyring/internal/shellescape ;;
esac
for path; do
	test -s "$work/$name/licenses/$path/LICENSE" || { echo "no license for $path" >&2 && exit 1; }
done

"$work/$name/kallisti-tui" --help >/dev/null
"$work/$name/kallisti-tui" --version >"$work/out"
cat "$work/out"

version=${name#kallisti-tui-}
version=${version%-"$platform"}
case $opus in
present) voice='voice codec loaded (libopus)' ;;
absent) voice='voice needs the libopus runtime' ;;
*) echo "say whether libopus is present or absent" >&2 && exit 1 ;;
esac
grep -Fq "kallisti-tui $version commit $commit " "$work/out" || { echo "wrong version or commit" >&2 && exit 1; }
grep -Fqx "$voice" "$work/out" || { echo "expected: $voice" >&2 && exit 1; }

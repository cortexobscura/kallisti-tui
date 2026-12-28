#!/bin/sh
# publish tested archives as a github release.
# usage: release-publish.sh DIR TAG COMMIT [--dry-run]
# COMMIT is what the archives were built from. a dry run does every check and
# prints the last command instead of running it. needs GH_TOKEN and GH_REPO.
set -eu
dir=$1 tag=$2 commit=$3 mode=${4-}
case $mode in
'' | --dry-run) ;;
*) echo "refused: unknown option $mode" >&2 && exit 1 ;;
esac

(cd "$dir" && sha256sum --strict -c SHA256SUMS)

# the tag may have moved while the archives were tested. with refs/ in front,
# github follows an annotated tag to its commit. without it, it does not.
found=$(gh api "repos/$GH_REPO/commits/refs/tags/$tag" --jq .sha)
if [ "$found" != "$commit" ]; then
	echo "refused: $tag points to $found, the archives are from $commit" >&2
	exit 1
fi

set -- "$tag" "$dir"/* --verify-tag --title "$tag" --generate-notes
case $tag in
*-rc.*) set -- "$@" --prerelease --latest=false ;;
esac
if [ "$mode" = --dry-run ]; then
	echo "would run: gh release create $*"
	exit 0
fi
gh release create "$@"

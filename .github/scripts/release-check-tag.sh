#!/bin/sh
# refuse a release tag that is malformed or points outside main.
# usage: release-check-tag.sh TAG, in a clone with full history.
set -eu
tag=$1
n='(0|[1-9][0-9]*)'
if ! printf '%s\n' "$tag" | grep -Eqx "v$n\.$n\.$n(-rc\.$n)?"; then
	echo "refused: $tag is not vX.Y.Z or vX.Y.Z-rc.N" >&2
	exit 1
fi
commit=$(git rev-parse --verify "refs/tags/$tag^{commit}")
if ! git merge-base --is-ancestor "$commit" refs/remotes/origin/main; then
	echo "refused: $tag points to $commit, which is not on main" >&2
	exit 1
fi
echo "$tag points to $commit on main"

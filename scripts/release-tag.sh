#!/bin/sh
# Tags commit $SHA with the version in package.json and starts the Release
# workflow on the tag. Does nothing when the tag exists. Run by
# .github/workflows/tag.yml; needs gh, GITHUB_REPOSITORY and SHA.

set -e

version="$(node -p "require('./package.json').version")"
tag="v$version"
printf '%s' "$version" | grep -Eqx '[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?' ||
  { echo "error: package.json version '$version' is neither X.Y.Z nor X.Y.Z-rc.N" >&2; exit 1; }

if git rev-parse -q --verify "refs/tags/$tag" > /dev/null; then
  echo "$tag exists already, nothing to release."
  exit 0
fi

# A tag without notes would stop the release and stay behind.
sh scripts/release-notes.sh "$tag" > /dev/null

gh api -X POST "repos/$GITHUB_REPOSITORY/git/refs" -f "ref=refs/tags/$tag" -f "sha=$SHA" > /dev/null
# A tag set with the workflow token triggers no workflow, so start it here.
gh workflow run release.yml --repo "$GITHUB_REPOSITORY" --ref "$tag"
echo "Tagged $SHA as $tag and started the release."

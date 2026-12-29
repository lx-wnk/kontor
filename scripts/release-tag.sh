#!/bin/sh
# Tags commit $SHA with the version in package.json and starts the Release
# workflow on the tag. Does nothing when the tag exists. Run by
# .github/workflows/tag.yml; needs gh, GITHUB_REPOSITORY, SHA, and CI_RUN_ID and
# CI_CONCLUSION of the CI run on that commit.

set -e

version="$(node -p "require('./package.json').version")"
tag="v$version"
printf '%s' "$version" | grep -Eqx '[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?' ||
  { echo "error: package.json version '$version' is neither X.Y.Z nor X.Y.Z-rc.N" >&2; exit 1; }

if git rev-parse -q --verify "refs/tags/$tag" > /dev/null; then
  echo "$tag exists already, nothing to release."
  exit 0
fi

# CI is also red when GitHub had no macOS runner for a job. That says nothing about
# the commit, and release.yml builds the app itself before it publishes. Anything
# else stops here, loudly: a skipped workflow would hide that the release is missing.
if [ "$CI_CONCLUSION" != success ]; then
  open="$(gh api "repos/$GITHUB_REPOSITORY/actions/runs/$CI_RUN_ID/jobs?per_page=100" --paginate --jq '
    .jobs[] | select(.conclusion != "success" and .conclusion != "skipped")
    | if .conclusion == "cancelled" and (.runner_id // 0) == 0 and any(.labels[]; startswith("macos"))
      then "no macOS runner" else "\(.name): \(.conclusion)" end' | sort -u)"
  if [ "$open" != "no macOS runner" ]; then
    echo "::error::$tag is not released, CI ended with $CI_CONCLUSION ($(echo "$open" | paste -sd ';' -)). Re-run its failed jobs, or merge a fix." >&2
    exit 1
  fi
  echo "::warning::CI got no macOS runner, so its desktop job did not run on this commit. $tag is released anyway."
fi

# A tag without notes would stop the release and stay behind.
sh scripts/release-notes.sh "$tag" > /dev/null

gh api -X POST "repos/$GITHUB_REPOSITORY/git/refs" -f "ref=refs/tags/$tag" -f "sha=$SHA" > /dev/null
# A tag set with the workflow token triggers no workflow, so start it here.
gh workflow run release.yml --repo "$GITHUB_REPOSITORY" --ref "$tag"
echo "Tagged $SHA as $tag and started the release."

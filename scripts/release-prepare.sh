#!/bin/sh
# Turns the [Unreleased] section of CHANGELOG.md into the VERSION section,
# dated today, and opens a new empty [Unreleased] above it. Commit the result,
# then tag vVERSION; the release workflow refuses a tag without its section.
# Only for a final version: a release candidate ships [Unreleased] as it is.
#
# Usage: release-prepare.sh VERSION [FILE]

set -e

version="${1#v}"
file="${2:-CHANGELOG.md}"
case "$version" in
  *-*)
    echo "error: $version is a release candidate. Release candidates take their notes from [Unreleased];" >&2
    echo "tag v$version directly. release-prepare runs only for the final version." >&2
    exit 2 ;;
  [0-9]*.[0-9]*.[0-9]*) ;;
  *) echo "usage: $0 MAJOR.MINOR.PATCH [FILE]" >&2; exit 2 ;;
esac
[ -f "$file" ] || { echo "error: $file not found" >&2; exit 2; }
if grep -q "^## \[$version\]" "$file"; then
  echo "error: $file already has a [$version] section" >&2
  exit 1
fi
grep -q '^## \[Unreleased\]' "$file" || { echo "error: $file has no [Unreleased] section" >&2; exit 1; }

repo="https://github.com/lx-wnk/kontor"
today="$(date -u +%Y-%m-%d)"
tmp="$(mktemp)"
awk -v v="$version" -v d="$today" -v repo="$repo" '
  /^## \[Unreleased\]/ { print; print ""; print "## [" v "] - " d; next }
  /^\[Unreleased\]: / {
    print "[Unreleased]: " repo "/compare/v" v "...HEAD"
    print "[" v "]: " repo "/releases/tag/v" v
    next
  }
  { print }
' "$file" > "$tmp"
mv "$tmp" "$file"

sh "$(dirname "$0")/release-notes.sh" "$version" "$file" > /dev/null
echo "CHANGELOG: [Unreleased] is now [$version] - $today. Review it, commit, then tag v$version."

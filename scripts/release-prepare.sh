#!/bin/sh
# Sets VERSION in package.json. For a final version it also sets it for the
# channel and the desktop app, turns the [Unreleased] section of CHANGELOG.md
# into the VERSION section, dated today, and opens a new empty [Unreleased]
# above it; a release candidate ships [Unreleased] as it is. Merging the result to main tags and releases it
# (.github/workflows/tag.yml).
#
# Usage: release-prepare.sh VERSION [FILE]   (from the repository root)

set -e

# set_version FILE KEY, FILE relative to the changelog's directory.
set_version() {
  path="$(dirname "$file")/$1"
  sed "s/^\( *\"$2\": \)\"[^\"]*\"/\1\"$version\"/" "$path" > "$path.tmp"
  mv "$path.tmp" "$path"
}

version="${1#v}"
file="${2:-CHANGELOG.md}"
case "$version" in
  [0-9]*.[0-9]*.[0-9]*-rc.[0-9]*)
    sh "$(dirname "$0")/release-notes.sh" "$version" "$file" > /dev/null
    set_version package.json version
    echo "package.json: $version. Merging this to main releases v$version with the [Unreleased] notes."
    exit 0 ;;
  *-*) echo "error: $version is not a release candidate X.Y.Z-rc.N" >&2; exit 2 ;;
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
set_version package.json version
set_version channel/package.json version
set_version desktop/wails.json productVersion
echo "CHANGELOG: [Unreleased] is now [$version] - $today, and the version files say $version."
echo "Review it; merging it to main releases v$version."

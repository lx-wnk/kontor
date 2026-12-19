#!/bin/sh
# Prints the CHANGELOG.md section of one release, without its heading: the
# GitHub release notes, and what the dashboard shows under "What's new".
# Fails when the section is missing or empty, so a tag cannot ship without one.
# A release candidate (VERSION-rc.N) without its own section ships [Unreleased]:
# it is tagged from main with no CHANGELOG commit.
#
# Usage: release-notes.sh VERSION [FILE]   (VERSION with or without a leading v)

set -e

version="${1#v}"
file="${2:-CHANGELOG.md}"
[ -n "$version" ] || { echo "usage: $0 VERSION [FILE]" >&2; exit 2; }
[ -f "$file" ] || { echo "error: $file not found" >&2; exit 2; }

section="$version"
case "$version" in
  *-*) grep -q "^## \[$version\]" "$file" || section="Unreleased" ;;
esac
notes="$(awk -v v="$section" '
  /^## \[/ { if (on) exit; on = (index($0, "## [" v "]") == 1); next }
  /^\[[^]]+\]: / { if (on) exit }
  on { print }
' "$file")"
# $(...) drops trailing blank lines; strip the leading ones.
notes="$(printf '%s\n' "$notes" | sed -e '/./,$!d')"
if [ -z "$notes" ] && [ "$section" = "Unreleased" ]; then
  echo "error: no notes for $version: [Unreleased] in $file is empty" >&2
  exit 1
elif [ -z "$notes" ]; then
  echo "error: no notes for $version in $file — run scripts/release-prepare.sh $version" >&2
  exit 1
fi
# GitHub caps a release body at 125000 characters and GoReleaser cuts longer
# notes mid-sentence. Past 120000, stop before the last whole entry (a "- " or
# "### " line) that fits and link the full section instead.
printf '%s\n' "$notes" | LC_ALL=C awk -v max=120000 -v url="https://github.com/lx-wnk/kontor/blob/v$version/CHANGELOG.md" '
  { size += length($0) + 1
    if (over || size > max) { over = 1; next }
    lines[NR] = $0
    if (/^(- |### )/) cut = NR - 1 }
  END {
    if (!over) { for (i = 1; i <= NR; i++) print lines[i]; exit }
    for (i = 1; i <= cut; i++) print lines[i]
    print ""; print "…"; print ""
    print "These notes are cut to fit a GitHub release; the full list is in [CHANGELOG.md](" url ")."
  }'

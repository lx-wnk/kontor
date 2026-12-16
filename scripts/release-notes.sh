#!/bin/sh
# Prints the CHANGELOG.md section of one release, without its heading: the
# GitHub release notes, and what the dashboard shows under "What's new".
# Fails when the section is missing or empty, so a tag cannot ship without one.
#
# Usage: release-notes.sh VERSION [FILE]   (VERSION with or without a leading v)

set -e

version="${1#v}"
file="${2:-CHANGELOG.md}"
[ -n "$version" ] || { echo "usage: $0 VERSION [FILE]" >&2; exit 2; }
[ -f "$file" ] || { echo "error: $file not found" >&2; exit 2; }

notes="$(awk -v v="$version" '
  /^## \[/ { if (on) exit; on = (index($0, "## [" v "]") == 1); next }
  /^\[[^]]+\]: / { if (on) exit }
  on { print }
' "$file")"
# $(...) drops trailing blank lines; strip the leading ones.
notes="$(printf '%s\n' "$notes" | sed -e '/./,$!d')"
if [ -z "$notes" ]; then
  echo "error: no notes for $version in $file — run scripts/release-prepare.sh $version" >&2
  exit 1
fi
printf '%s\n' "$notes"

#!/bin/sh
# Checks scripts/release-notes.sh: a small section passes through unchanged,
# an oversized one is cut at an entry boundary below GitHub's body limit.
set -e
dir="$(mktemp -d)"; trap 'rm -rf "$dir"' EXIT
notes="$(dirname "$0")/release-notes.sh"

printf '## [Unreleased]\n\n## [1.0.0] - 2026-01-01\n\n### Fixed\n\n- one\n- two\n' > "$dir/small.md"
[ "$(sh "$notes" v1.0.0 "$dir/small.md")" = "$(printf '### Fixed\n\n- one\n- two')" ] || { echo "FAIL: small section changed" >&2; exit 1; }

{ printf '## [2.0.0] - 2026-01-01\n\n### Added\n\n'
  i=0; while [ $i -lt 2000 ]; do printf -- '- entry %s %0100d\n  - nested detail\n' $i 0; i=$((i + 1)); done; } > "$dir/big.md"
sh "$notes" 2.0.0 "$dir/big.md" > "$dir/out.md"
[ "$(wc -c < "$dir/out.md")" -le 125000 ] || { echo "FAIL: notes over the GitHub limit" >&2; exit 1; }
tail -1 "$dir/out.md" | grep -q 'blob/v2.0.0/CHANGELOG.md' || { echo "FAIL: no link to the full notes" >&2; exit 1; }
grep -v -e '^$' -e '^…$' -e '^These notes' "$dir/out.md" | tail -1 | grep -q '^  - nested detail$' || { echo "FAIL: cut inside an entry" >&2; exit 1; }
echo "release-notes: ok"

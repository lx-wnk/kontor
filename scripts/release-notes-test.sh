#!/bin/sh
# Checks scripts/release-notes.sh: a small section passes through unchanged,
# an oversized one is cut at an entry boundary below GitHub's body limit, and a
# release candidate without its own section ships [Unreleased].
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
printf '## [Unreleased]\n\n### Added\n\n- beta\n\n## [1.0.0] - 2026-01-01\n\n- one\n' > "$dir/rc.md"
[ "$(sh "$notes" v1.1.0-rc.1 "$dir/rc.md")" = "$(printf '### Added\n\n- beta')" ] || { echo "FAIL: release candidate did not ship [Unreleased]" >&2; exit 1; }
printf '## [Unreleased]\n\n## [1.1.0-rc.1] - 2026-01-02\n\n- own\n' > "$dir/rcown.md"
[ "$(sh "$notes" 1.1.0-rc.1 "$dir/rcown.md")" = "- own" ] || { echo "FAIL: release candidate ignored its own section" >&2; exit 1; }
printf '## [Unreleased]\n\n## [1.0.0] - 2026-01-01\n\n- one\n' > "$dir/rcempty.md"
if sh "$notes" 1.1.0-rc.1 "$dir/rcempty.md" 2>/dev/null; then echo "FAIL: empty [Unreleased] shipped" >&2; exit 1; fi
if sh "$notes" 1.1.0 "$dir/rc.md" 2>/dev/null; then echo "FAIL: a final version shipped [Unreleased]" >&2; exit 1; fi
if sh "$(dirname "$0")/release-prepare.sh" 1.1.0-rc.1 "$dir/rc.md" 2>/dev/null; then echo "FAIL: prepare accepted a release candidate" >&2; exit 1; fi
cmp -s "$dir/rc.md" - <<'EOF2' || { echo "FAIL: prepare touched the file" >&2; exit 1; }
## [Unreleased]

### Added

- beta

## [1.0.0] - 2026-01-01

- one
EOF2
echo "release-notes: ok"

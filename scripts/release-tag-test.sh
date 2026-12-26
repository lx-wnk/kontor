#!/bin/sh
# Self-check for release-tag.sh and release-prepare.sh, with a stub gh.

set -e

src="$(cd "$(dirname "$0")" && pwd)"
dir="$(mktemp -d)"
trap 'rm -rf "$dir"' EXIT
mkdir "$dir/bin" "$dir/scripts" "$dir/channel" "$dir/desktop"
cp "$src"/release-*.sh "$dir/scripts/"
printf '#!/bin/sh\necho "$*" >> "%s/calls"\n' "$dir" > "$dir/bin/gh"
chmod +x "$dir/bin/gh"
PATH="$dir/bin:$PATH"
export PATH GITHUB_REPOSITORY=o/r SHA=abc
cd "$dir"

fail() { echo "FAIL: $1" >&2; exit 1; }
calls() { cat calls 2>/dev/null || true; }

printf '{\n  "name": "k",\n  "version": "0.1.0",\n  "x": 9\n}\n' > package.json
cp package.json channel/package.json
printf '{\n  "info": {\n    "productVersion": "0.1.0"\n  }\n}\n' > desktop/wails.json
printf '# C\n\n## [Unreleased]\n\n### Fixed\n\n- A fix.\n\n## [0.1.0] - 2026-01-01\n\n- First.\n\n[Unreleased]: u\n' > CHANGELOG.md
git init -q . && git add -A && git -c user.name=t -c user.email=t@t commit -qm x && git tag v0.1.0

sh scripts/release-tag.sh > /dev/null
[ -z "$(calls)" ] || fail "an existing tag was released again"

sh scripts/release-prepare.sh 0.2.0-rc.1 > /dev/null
grep -q '"version": "0.2.0-rc.1"' package.json || fail "candidate version not set"
git diff --quiet CHANGELOG.md channel desktop || fail "a candidate changed more than package.json"
sh scripts/release-tag.sh > /dev/null
[ "$(calls)" = "api -X POST repos/o/r/git/refs -f ref=refs/tags/v0.2.0-rc.1 -f sha=abc
workflow run release.yml --repo o/r --ref v0.2.0-rc.1" ] || fail "candidate: $(calls)"

rm calls
sh scripts/release-prepare.sh 0.2.0 > /dev/null
grep -q '"version": "0.2.0"' package.json || fail "final version not set"
grep -q '"productVersion": "0.2.0"' desktop/wails.json || fail "desktop version not set"
grep -q '"version": "0.2.0"' channel/package.json || fail "channel version not set"
grep -q '^## \[0.2.0\]' CHANGELOG.md || fail "no section for the final version"

for bad in 0.3.0 '0.2.0;x' 0.2.0-beta; do
  sed "s/\"version\": \"0[^\"]*\"/\"version\": \"$bad\"/" package.json > p && mv p package.json
  if sh scripts/release-tag.sh > /dev/null 2>&1; then fail "$bad was tagged"; fi
done
[ -z "$(calls)" ] || fail "a refused version reached GitHub: $(calls)"
echo "release-tag: ok"

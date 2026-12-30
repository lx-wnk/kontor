#!/bin/sh
# Self-check for release-tag.sh and release-prepare.sh, with a stub gh.

set -e

src="$(cd "$(dirname "$0")" && pwd)"
dir="$(mktemp -d)"
trap 'rm -rf "$dir"' EXIT
mkdir "$dir/bin" "$dir/scripts" "$dir/channel" "$dir/desktop"
cp "$src"/release-*.sh "$dir/scripts/"
# Answers the job list of the CI run from ./jobs through the script's own --jq filter.
cat > "$dir/bin/gh" <<EOF
#!/bin/sh
case "\$*" in
  *"/runs/7/jobs"*) for filter; do :; done; exec jq -r "\$filter" "$dir/jobs" ;;
esac
echo "\$*" >> "$dir/calls"
EOF
chmod +x "$dir/bin/gh"
PATH="$dir/bin:$PATH"
export PATH GITHUB_REPOSITORY=o/r SHA=abc CI_RUN_ID=7 CI_CONCLUSION=success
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
# job NAME CONCLUSION LABEL RUNNER_ID
job() { printf '{"name":"%s","conclusion":"%s","labels":["%s"],"runner_id":%s}' "$@"; }
jobs() { (IFS=,; printf '{"jobs":[%s]}' "$*") > jobs; }
ok="$(job Build success ubuntu-latest 5)"
no_mac="$(job Desktop cancelled macos-15-intel 0)"

jobs "$ok" "$(job PR skipped ubuntu-latest 0)" "$no_mac"
CI_CONCLUSION=failure sh scripts/release-tag.sh > /dev/null
[ "$(calls | wc -l)" -eq 2 ] || fail "a macOS job without a runner held the release back: $(calls)"
rm calls

refused() {
  if CI_CONCLUSION="$1" sh scripts/release-tag.sh > out 2>&1; then fail "$2 did not fail the workflow"; fi
  [ -z "$(calls)" ] || fail "$2 was released: $(calls)"
  grep -q '^::error::v0.2.0-rc.1 ' out || fail "$2: the error does not name the version: $(cat out)"
}
jobs "$ok" "$(job Desktop failure macos-15-intel 5)"
refused failure "a failed macOS job"
jobs "$ok" "$(job Desktop cancelled macos-15-intel 5)"
refused failure "a macOS job cancelled while it ran"
jobs "$(job Build failure ubuntu-latest 5)" "$no_mac"
refused failure "a failed job next to a macOS job without a runner"
jobs "$(job Build cancelled ubuntu-latest 0)"
refused failure "a Linux job without a runner"
jobs
refused startup_failure "a CI run without jobs"

# A red CI is not the Tag workflow's business while there is nothing to release.
git tag v0.2.0-rc.1
CI_CONCLUSION=failure sh scripts/release-tag.sh > /dev/null || fail "red CI without a new version failed the workflow"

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

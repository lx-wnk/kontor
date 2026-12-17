#!/usr/bin/env sh
# smoke-health.sh BASE_URL TAG — wait up to 90s for BASE_URL/api/system/health
# to report status ok and the version of TAG (a leading "v" is ignored on both
# sides: the CLI and the app stamp it differently). Used by install-smoke.yml.
set -eu
url="$1/api/system/health"
want="${2#v}"
i=0
while [ "$i" -lt 90 ]; do
  if body=$(curl -fsS --max-time 2 "$url" 2>/dev/null); then
    got=$(printf '%s' "$body" | sed -n 's/.*"version":"\([^"]*\)".*/\1/p')
    case "$body" in *'"status":"ok"'*) ;; *) echo "unexpected health: $body" >&2; exit 1 ;; esac
    [ "${got#v}" = "$want" ] || { echo "version $got, want $want" >&2; exit 1; }
    echo "ok: $url reports $got"
    exit 0
  fi
  i=$((i + 1))
  sleep 1
done
echo "no answer from $url after 90s" >&2
exit 1

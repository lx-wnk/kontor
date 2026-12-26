#!/usr/bin/env bash
# Permission bridge for the agent dashboard.
#
# Registered as a PermissionRequest and a Notification hook. Claude Code writes
# the event as JSON on stdin and reads this script's stdout, which it interprets
# as the answer to the permission prompt it is about to show.
#
# Because stdout IS a security decision, this script prints only a response it
# has verified: HTTP 200, and signed with the pairing secret over this very
# request. Everything else — a 401 from a rotated secret, an unrelated process on
# the port, a transport failure, a missing secret, no curl — prints nothing, and
# Claude Code then does exactly what it does without this hook installed: it asks
# in the terminal. Silence is the safe answer, so every path that is not a
# verified decision takes it.
#
# Environment:
#   KONTOR_URL           default http://127.0.0.1:13120
#   KONTOR_HOOKS_SECRET  overrides the hooks secret file below
#
# Both secrets are read from ~/.claude (0600, written by the server on first
# boot) rather than required in the environment: a session started by hand in a
# terminal inherits no Kontor variables, and putting a secret in settings.json
# would leave it in a file meant to be shared. The pairing secret has no
# environment variable at all, because an agent can read its environment.
set -u

url="${KONTOR_URL:-${DASHBOARD_URL:-http://127.0.0.1:13120}}"
secret="${KONTOR_HOOKS_SECRET:-${DASHBOARD_HOOKS_SECRET:-}}"
# Both file names are read: the server keeps using whichever already exists, so
# a script installed after the rename still has to find a secret written before
# it.
for secret_file in "${HOME}/.claude/kontor-hooks-secret" "${HOME}/.claude/dashboard-hooks-secret"; do
  if [ -z "$secret" ] && [ -r "$secret_file" ]; then
    secret="$(tr -d '[:space:]' < "$secret_file")"
  fi
done
payload="$(cat)"

[ -n "$secret" ] || exit 0
command -v curl >/dev/null 2>&1 || exit 0

# Neither the secret nor the payload may be in argv: process arguments are
# world-readable on a default Linux, and a long file to write would not fit.
# printf is a shell builtin, so it has no argv of its own. noproxy keeps a
# loopback call on loopback — curl otherwise honours an inherited http_proxy and
# would send the tool input and this header to it.
post() {
  printf '%s' "$payload" | curl -sS --fail --connect-timeout 2 \
    --config <(printf 'header = "Authorization: Bearer %s"\nnoproxy = "*"\n' "$secret") \
    -H 'Content-Type: application/json' \
    --data-binary @- \
    "$@"
}

if [ "${1:-permission}" = notification ]; then
  # Fire-and-forget: this only records that the terminal is asking. Any other
  # argument falls through to the permission path below, so the dispatch is a
  # single explicit test rather than a case with no default arm.
  post -m 5 -o /dev/null "$url/api/hooks/notification" >/dev/null 2>&1
  exit 0
fi

# A session started before an update still runs this script as a PreToolUse hook,
# for every tool call. That is not a prompt, so there is nothing to ask.
case "$payload" in
  *'"hook_event_name":"PermissionRequest"'* | *'"hook_event_name": "PermissionRequest"'*) ;;
  *) exit 0 ;;
esac

pairing_file="${HOME}/.claude/kontor-pairing-secret"
[ -r "$pairing_file" ] || exit 0
pairing="$(tr -d '[:space:]' < "$pairing_file")"
[ "${#pairing}" -ge 32 ] || exit 0

if command -v sha256sum >/dev/null 2>&1; then
  sha256() { sha256sum; }
elif command -v shasum >/dev/null 2>&1; then
  sha256() { shasum -a 256; }
else
  exit 0
fi

nonce="$(od -An -N16 -tx1 /dev/urandom | tr -d '[:space:]')"
[ "${#nonce}" -eq 32 ] || exit 0

# --max-time must outlast the server's own hold (580s) so the server is the one
# that decides to give up, and must stay under the `timeout` configured for this
# hook in settings (600s) so Claude Code's fallback is not what cuts us off.
#
# A background subagent's terminal prompt waits for this script. The server gives
# it back after 25 seconds; if it hangs instead, do so here. An argument named
# agent_id shortens the wait as well, which costs only the answer from Kontor.
limit=590
case "$payload" in
  *'"agent_id":"'* | *'"agent_id": "'*) limit=30 ;;
esac

ask() {
  local response signature decision digest expected
  response="$(post -H "X-Kontor-Nonce: $nonce" -m "$limit" "$url/api/hooks/permission" 2>/dev/null)" || return

  # "<signature>\n<decision>"; a server with no decision answers "{}".
  signature="${response%%$'\n'*}"
  decision="${response#*$'\n'}"
  [ "${#signature}" -eq 64 ] && [ "$decision" != "$response" ] || return

  # The same value as pairing.SignDecision on the server.
  digest="$(printf '%s' "$payload" | sha256)"
  expected="$(printf '%s\n%s\n%s\n%s\n%s' "$pairing" "$nonce" "${digest%% *}" "$decision" "$pairing" | sha256)"
  [ "${expected%% *}" = "$signature" ] && printf '%s\n' "$decision"
}

# Claude Code ends this script when the prompt is answered or cancelled in the
# terminal. bash does not pass that on to a running curl, and Kontor would keep
# offering a prompt that is gone. Job control gives the background job its own
# process group, so the whole of it can be ended.
set -m
ask &
trap 'kill -TERM -- "-$!" 2>/dev/null; exit 0' TERM INT HUP
wait "$!"
exit 0

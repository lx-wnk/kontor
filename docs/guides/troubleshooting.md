# Troubleshooting

## Restart

`POST /api/admin/restart` triggers a validated, graceful restart. The endpoint refuses with **409** if an active `auth_provider` plugin is currently unhealthy — restarting in that state would cause an auth lockout on the next boot.

**Activating an `auth_provider` plugin requires a restart to apply** (auth is boot-wired, not live-reloadable).

**Default (`KONTOR_RESTART_MODE=reexec`):** the process re-execs itself in place — same PID, no supervisor needed. Works with plain `./bin/kontor serve`.

**Rebuilding first.** A plain restart re-execs the *same binary on disk*, so it never picks up a merged change. Send `{"rebuild": true}` — or use **Rebuild and restart** in **Settings → Advanced → Server** — and the server builds first and only relaunches if that succeeded. A failed build answers **500** with the last 40 lines of output and leaves the running binary untouched. The build command is fixed in Go; nothing from the request reaches it.

The status bar warns when the running build is older than the source it was built from, comparing the binary's stamped version against `git describe` in the server's working directory. If either is unknown, no warning is shown.

**Supervised (`KONTOR_RESTART_MODE=exit`):** the process exits cleanly so the supervisor relaunches it.

| Supervisor | Required config |
|---|---|
| systemd | `Restart=always` in the service unit |
| launchd | `KeepAlive` in the plist |
| Wrapper loop | `while true; do ./bin/kontor serve; done` |

## Where is the log?

The macOS app writes to `~/Library/Logs/Kontor/kontor.log` ([details](desktop.md#log-file)). `kontor serve` logs to its
standard output: the terminal it runs in, or wherever a supervisor such as launchd or systemd sends it.

## The claude CLI is not found

Fleet then says *Kontor can't find the claude CLI* for each account and lists none of its claude.ai
sessions. Kontor looks `claude` up on the server's own `PATH`. The macOS app reads your login shell's
`PATH` at startup and, failing that, adds `~/.local/bin`, `~/.claude/local`, `/opt/homebrew/bin` and
`/usr/local/bin` ([Desktop app](desktop.md)). If `claude` lives somewhere else, add that directory to
`PATH` in your shell's login or rc file (for zsh, `~/.zprofile` or `~/.zshrc`) and restart Kontor, or
start Kontor once from a terminal where `which claude` works.

## Locked out?

A bad `auth.mode` or a broken `auth_provider` plugin can lock you out of the UI. The CLI edits the SQLite database directly, so it works even while the server is down:

```bash
kontor plugins disable <id>          # a broken auth_provider plugin keeps the server from starting
kontor settings set auth.mode none   # turn the login off, then restart the server
```

See [Configuration](configuration.md) for the full settings/grants/plugins CLI reference.

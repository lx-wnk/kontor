# Installing Kontor

Kontor is a single self-contained binary that embeds its own web UI. No Go, Node.js, or
build tools are needed at runtime. It runs on macOS 13 (Ventura) or later and on Linux.

**Prerequisite for all methods:** [Claude Code](https://claude.ai/code) must be installed and have
been run at least once — the dashboard reads the session data Claude Code writes to `~/.claude`.

---

## Desktop app (macOS)

The app runs the dashboard itself in a native window; it needs no `kontor serve` and no browser.
One build runs on Apple silicon and Intel.

1. Download **[Kontor.dmg](https://github.com/lx-wnk/kontor/releases/latest/download/Kontor.dmg)** (always the latest release).
2. Open it and drag **Kontor** onto **Applications**.
3. Start **Kontor** from Launchpad or Spotlight.

A release without an Apple Developer ID signature is blocked on the first start: macOS says it
cannot verify Kontor. Close the dialog with **Done**, choose **Open Anyway** in System Settings ›
Privacy & Security, and confirm. Later starts open normally. Notarized releases open right away.
A notarized app updates itself, see [Updating](#updating); otherwise drag the app from the new DMG onto
Applications and replace the old one.

Or install it from the terminal, which skips the blocked first start:

```sh
curl -fsSL https://raw.githubusercontent.com/lx-wnk/kontor/main/install.sh | sh -s -- --app
```

It downloads `Kontor_<version>_macos.zip` from the latest release, verifies its checksum, and
installs `Kontor.app` into `/Applications`, or into `~/Applications` when `/Applications` is not
writable. Run it again to update; `KONTOR_VERSION` pins a release as for the CLI.

---

## Option A — One-liner (binary, macOS / Linux)

```sh
curl -fsSL https://raw.githubusercontent.com/lx-wnk/kontor/main/install.sh | sh
```

Downloads the latest release archive for your platform, verifies the checksum, and installs
`kontor` to `~/.local/bin` (or `/usr/local/bin` if writable). After install:

```sh
kontor serve
```

Then, in a second terminal, run `kontor open`. It opens **http://127.0.0.1:13120** in your browser
and pairs that browser, so that it may answer permission prompts. Opening the address by hand works
too; that browser then shows prompts without being able to answer them. If Kontor runs as a service
(systemd, launchd), run `kontor open` as the same user in any terminal; `kontor open --print` prints
the link instead, for another browser. A browser can only be paired at `127.0.0.1` or over `https`,
not at `localhost`.

To pin a specific version or choose a different install dir:

```sh
KONTOR_VERSION=v0.1.0 KONTOR_BIN_DIR=~/bin \
  sh -c "$(curl -fsSL https://raw.githubusercontent.com/lx-wnk/kontor/main/install.sh)"
```

You can also download the archive for your platform from the
[releases page](https://github.com/lx-wnk/kontor/releases), extract it, and move `kontor` onto
your `PATH`. The binary is not signed: on macOS, a copy downloaded with a browser is quarantined
and Gatekeeper refuses to run it. Clear the flag once with
`xattr -d com.apple.quarantine /path/to/kontor`. The one-liner does not need this.

---

## Option B — Docker

```sh
docker run --rm \
  -p 127.0.0.1:13120:13120 \
  -e KONTOR_HOST=0.0.0.0 \
  -e KONTOR_REMOTES_ENABLED=true \
  --user "$(id -u):$(id -g)" -w / \
  -e HOME="$HOME" \
  -v ~/.claude:"$HOME/.claude" \
  ghcr.io/lx-wnk/kontor:latest
```

Then open the link that `docker exec <container> kontor open --print` prints; it works once, for one
minute, and lets that browser answer permission prompts. **http://127.0.0.1:13120** by itself works too,
without answering them.

**Notes:**
- The link is bound to the port Kontor listens on. To publish another one, change both sides
  (`-p 127.0.0.1:8080:8080 -e KONTOR_PORT=8080`), not only the first.
- The `-p 127.0.0.1:13120:13120` binding keeps the port on loopback — never use `-p 13120:13120`
  (which binds `0.0.0.0` on the host) as the dashboard reads sensitive Claude session data.
- `-e KONTOR_HOST=0.0.0.0` is required *inside the container*: the dashboard defaults to
  `127.0.0.1`, which inside a container's isolated network namespace would listen only on the
  container's own loopback — Docker's published port would then get connection-refused. Binding
  `0.0.0.0` here is safe **because the host-side publish above is pinned to `127.0.0.1:`**, so the
  dashboard remains reachable only from your machine. `KONTOR_REMOTES_ENABLED=true` is required
  for the server to boot on a non-loopback host (a guard against accidental exposure). Do **not**
  pair these flags with `-p 0.0.0.0:13120:13120` — that would expose the dashboard on your network.
- The `~/.claude` mount must be writable. Kontor reads your sessions there and keeps its own files next
  to them: the database `kontor-tasks.db`, `kontor-hooks-secret`, `kontor-pairing-secret` and
  `kontor-secret.key`. With `:ro` it does not start.
- `--user` runs the container as you, because only you can read `~/.claude`; without it the image runs
  as its own user `nonroot` and stops with "permission denied". `HOME` and `-w /` go with it: the
  image's own home and working directory, `/home/nonroot`, are closed to every other user.
- `~/.claude` has the same path inside and outside. Keep it that way: Settings › Claude Code hooks
  writes absolute paths into `~/.claude/settings.json`, which Claude Code on your machine reads too.
- `~/.claude` must exist before the first start, otherwise Docker creates it owned by root.
- The container uses the same database as a `kontor` installed on the machine. Run one of the two, not both.
- If your Claude config dir differs from `~/.claude` (e.g. you have `CLAUDE_CONFIG_DIR=~/.claude-work`),
  add `-e CLAUDE_CONFIG_DIR="$HOME/.claude-work" -v ~/.claude-work:"$HOME/.claude-work"`. Keep the
  `~/.claude` mount as well: the database and the secrets stay there.

**No running agents:** the image has no `ps` and a container has its own process namespace, so Fleet
stays empty in Docker; `--pid=host` does not change that. Agents cannot be started from it either: the
image holds no `claude`. Insights and History, which read the session files, work. To see and control
running agents, use the binary install.

---

## Updating

Kontor checks once a day for a new release and shows **Kontor x.y.z available**
in the top bar. That badge, and **Show update…** in Settings › General › Updates, open a dialog with
what is new:

- **Update and restart** downloads the update, checks it, installs it and restarts Kontor. The page
  reloads by itself. You can cancel until installing starts. Local sessions keep running; what runs
  inside Kontor (refinement chats and stages of ACP or API spawners) is interrupted, and the dialog says so.
- **Skip this version** hides the badge until a newer version is out. Settings still offers the skipped one.
- **Later** closes the dialog.

How it updates depends on how you installed it:

- **One-liner (Option A):** Kontor downloads the release archive, checks it against the release's
  `checksums.txt` and replaces the binary. Running the one-liner again does the same.
- **Desktop app:** Kontor downloads `Kontor_<version>_macos.zip`, checks it against `checksums.txt`,
  its version, and its signature: only an app signed by the same developer as the running one is
  accepted. Then it replaces the app and opens the new one. The dialog says so when that is not
  possible: the app runs from the disk image or from a temporary place macOS chose (move it to
  Applications), your user may not replace it, or it is not signed with a certificate. Then use the
  DMG, or quit the app and run the `--app` one-liner again.
- **Homebrew:** the dialog shows the `brew upgrade` command, also for an app a cask installed.
- **Docker:** `docker pull ghcr.io/lx-wnk/kontor:latest`, then recreate the container.
  A release candidate is not tagged `latest`: pull its version tag, e.g.
  `ghcr.io/lx-wnk/kontor:0.4.0-rc.1`.
- **Source build:** no automatic check, since it has no version to compare; pull and rebuild.

The check asks `api.github.com`; turn it off with **Check for updates** under
Settings › Advanced › Raw keys. See [PRIVACY.md](../../PRIVACY.md).

### Beta: release candidates

A release candidate (`v0.4.0-rc.1`) comes out before a final release so it can be tried first. To be
offered release candidates, turn on **Beta: release candidates** in Settings › General › Updates
(`updates.prerelease`, off by default). Kontor then offers the highest release, candidate or full,
and the badge and Settings mark a candidate as *Release candidate*. Turn it off and only full
releases are offered again; a candidate you run still gets its final release (`0.4.0` is newer than
`0.4.0-rc.1`), never an older one. Switching asks GitHub again at once while checks are on.

The one-liner, `Kontor.dmg` and Docker `latest` always stay on the newest full release. To install a
candidate directly, pin it: `KONTOR_VERSION=v0.4.0-rc.1` for the one-liner or the `--app` one-liner,
or the image tag `ghcr.io/lx-wnk/kontor:0.4.0-rc.1`.

---

## Option C — Build from source

See [CONTRIBUTING.md](../../CONTRIBUTING.md) for prerequisites and dev setup.

```sh
git clone https://github.com/lx-wnk/kontor.git
cd kontor
pnpm install     # frontend dependencies
pnpm build       # builds the Vue SPA into server/frontend/dist
task build       # embeds SPA → bin/kontor
./bin/kontor serve
```

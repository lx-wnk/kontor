# Installing Kontor

Kontor is a single self-contained binary that embeds its own web UI. No Go, Node.js, or
build tools are needed at runtime. macOS and Linux only.

**Prerequisite for all methods:** [Claude Code](https://claude.ai/code) must be installed and have
been run at least once — the dashboard reads the session data Claude Code writes to `~/.claude`.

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

Then open **http://localhost:13120**.

To pin a specific version or choose a different install dir:

```sh
KONTOR_VERSION=v0.1.0 KONTOR_BIN_DIR=~/bin \
  sh -c "$(curl -fsSL https://raw.githubusercontent.com/lx-wnk/kontor/main/install.sh)"
```

You can also download the archive for your platform from the
[releases page](https://github.com/lx-wnk/kontor/releases), extract it, and move `kontor` onto
your `PATH`. The binary is not signed: on macOS, a copy downloaded with a browser is quarantined
and Gatekeeper refuses to run it. Clear the flag once with
`xattr -d com.apple.quarantine /path/to/kontor`. The one-liner and Homebrew do not need this.

---

## Option B — Homebrew (macOS)

```sh
brew install lx-wnk/tap/kontor
```

Installs the `kontor` cask from the `lx-wnk/tap` tap (created as part of the release
process). Homebrew Cask is macOS-only — on Linux use Option A (binary) or Option C (Docker)
instead. After install:

```sh
kontor serve
```

---

## Option C — Docker

```sh
docker run --rm \
  -p 127.0.0.1:13120:13120 \
  -e KONTOR_HOST=0.0.0.0 \
  -e KONTOR_REMOTES_ENABLED=true \
  -v ~/.claude:/home/nonroot/.claude:ro \
  ghcr.io/lx-wnk/kontor:latest
```

Then open **http://localhost:13120**.

**Security notes:**
- The `-p 127.0.0.1:13120:13120` binding keeps the port on loopback — never use `-p 13120:13120`
  (which binds `0.0.0.0` on the host) as the dashboard reads sensitive Claude session data.
- `-e KONTOR_HOST=0.0.0.0` is required *inside the container*: the dashboard defaults to
  `127.0.0.1`, which inside a container's isolated network namespace would listen only on the
  container's own loopback — Docker's published port would then get connection-refused. Binding
  `0.0.0.0` here is safe **because the host-side publish above is pinned to `127.0.0.1:`**, so the
  dashboard remains reachable only from your machine. `KONTOR_REMOTES_ENABLED=true` is required
  for the server to boot on a non-loopback host (a guard against accidental exposure). Do **not**
  pair these flags with `-p 0.0.0.0:13120:13120` — that would expose the dashboard on your network.
- The `~/.claude` mount is read-only (`:ro`). The dashboard never writes to your config dir.
- The image runs as the non-root `nonroot` user (home `/home/nonroot`), so the mount target is
  `/home/nonroot/.claude`.
- If your Claude config dir differs from `~/.claude` (e.g. you have `CLAUDE_CONFIG_DIR=~/.claude-work`),
  mount that path instead and set `-e CLAUDE_CONFIG_DIR=/home/nonroot/.claude` inside the container.

**Process monitoring limitation:** Docker containers have an isolated process namespace.
The dashboard can only see processes inside the container unless you add `--pid=host`
(Linux only; requires elevated privileges). For local development monitoring, the binary or
Homebrew installs are recommended.

---

## Updating

Kontor checks once a day for a new release and shows **Kontor x.y.z available**
in the top bar; Settings › Updates lists what is new. How it updates depends on
how you installed it:

- **One-liner (Option A):** **Update to x.y.z and restart** downloads the release
  archive, checks it against the release's `checksums.txt`, replaces the binary
  and restarts. Running the one-liner again does the same.
- **Homebrew:** `brew upgrade --cask lx-wnk/tap/kontor` (the dashboard shows the
  command; it does not replace a file Homebrew owns).
- **Docker:** `docker pull ghcr.io/lx-wnk/kontor:latest`, then recreate the container.
- **Desktop app:** the dashboard links the release page; it does not replace itself.
- **Source build:** no automatic check, since it has no version to compare; pull and rebuild.

The check asks `api.github.com`; turn it off with **Check for updates** under
Settings › Server. See [PRIVACY.md](../../PRIVACY.md).

---

## Option D — Build from source

See [CONTRIBUTING.md](../../CONTRIBUTING.md) for prerequisites and dev setup.

```sh
git clone https://github.com/lx-wnk/kontor.git
cd kontor
pnpm install     # frontend dependencies
pnpm build       # builds the Vue SPA into server/frontend/dist
task build       # embeds SPA → bin/kontor
./bin/kontor serve
```

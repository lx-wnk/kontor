# Releasing Kontor

This document is for repository maintainers. End users: see [docs/guides/install.md](guides/install.md).

## Version scheme

[Semantic Versioning](https://semver.org): `vMAJOR.MINOR.PATCH`. The first public release is `v0.1.0`.
Use a `v` prefix on all tags (`v0.1.0`, not `0.1.0`).

## One-time setup (per repo / secrets)

These steps are done once and do not repeat per release.

### 1. Verify GHCR is enabled

`ghcr.io/lx-wnk/kontor` images are pushed using the `GITHUB_TOKEN` (no extra secret needed)
because `.github/workflows/release.yml` has `permissions.packages: write` and a `docker/login-action`
step that logs in to GHCR.

After the first image is pushed, the package visibility may default to private. Set it to public at:
`https://github.com/lx-wnk?tab=packages` → `kontor` → **Package settings → Change visibility → Public**.

## Release steps (per release)

1. **Update CHANGELOG.md** — `task release:prepare -- X.Y.Z` renames `## [Unreleased]` to
   `## [X.Y.Z] - YYYY-MM-DD`, adds a new blank `## [Unreleased]` above it and sets the version in
   `package.json`, `channel/package.json` and `desktop/wails.json`. For a release candidate
   (`X.Y.Z-rc.N`) it only sets `package.json`. That section is the
   GitHub release notes (`scripts/release-notes.sh`, check with `task release:notes -- X.Y.Z`). A
   section over 120000 bytes is cut at the last whole entry that fits, with a link to the full
   `CHANGELOG.md` at the tag, because GitHub caps a release body at 125000 characters.

2. **Merge it to `main`: this is the release.** Anyone who can merge to `main` can release.

3. **The tag sets itself.** When CI is green on `main`, `.github/workflows/tag.yml` runs
   `scripts/release-tag.sh`: if the version in `package.json` has no tag yet, it tags the commit
   and starts the Release workflow on that tag. If the only thing missing is a macOS job that got no
   runner, it releases anyway with a warning, because the Release workflow builds the app itself. If
   CI failed for any other reason and the version has no tag yet, the **Tag** workflow fails and
   names the jobs; re-run them (**Re-run failed jobs**) and it runs again. If the tag exists but no release started, start it
   from the Actions tab (**Release › Run workflow**, with the tag as the ref). Pushing a `v*` tag
   by hand still works.

4. **Watch the Release workflow** at `https://github.com/lx-wnk/kontor/actions`.
   It runs GoReleaser, which:
   - Builds four binaries (darwin/linux × amd64/arm64)
   - Creates four `.tar.gz` archives + `checksums.txt` → assets of a **draft** release
   - Builds and pushes the multi-arch Docker image `ghcr.io/lx-wnk/kontor:{version}` and
     `:latest` (a single manifest covering `linux/amd64` + `linux/arm64`)

   After that, the `desktop` job (`.github/workflows/desktop-release.yml`) builds the macOS app on
   an Apple-silicon runner (`task desktop:release`) and attaches `Kontor.dmg` and
   `Kontor_{version}_macos.zip` to the draft, adding their lines to `checksums.txt`. If it gets no
   runner (GitHub cancels a job after 15 minutes in the queue) or fails, `desktop-intel` does the
   same on `macos-15-intel`. Then `publish` makes the release public.

   The release stays a draft until then because this repository has **immutable releases**
   (Settings › General › Releases): once published, a release takes no new assets, so the app
   could not be added afterwards. If both macOS jobs fail, the draft stays unpublished (the Docker
   image is already pushed); fix the cause and use **Re-run failed jobs**, which uploads the app
   again and publishes.

   Last, the `smoke` job (`.github/workflows/install-smoke.yml`) installs the release the way users
   do and checks that each install answers on `/api/system/health` with the tagged version:
   - Linux: the `install.sh` one-liner and the `docker run` command copied out of `docs/guides/install.md`.
   - macOS: `install.sh --app` (it also checks the signature and both architectures), the CLI,
     and `Kontor.dmg` (checksum, the app and the `Applications` link inside).

   Run it for an existing tag from the Actions tab (**Install smoke test › Run workflow**). It does
   not cover the first start from a browser download (Gatekeeper) or how the window looks: check
   those by hand. The `desktop` job signs and notarizes the app only when the Developer ID secrets
   exist (see [desktop-distribution.md](desktop-distribution.md#developer-id-signing-and-notarization));
   otherwise it warns, and the app is ad-hoc signed.

5. **Verify** (the `smoke` job covers the install paths; this is the rest):
   - GitHub release page shows four archives, `Kontor.dmg`, `Kontor_{version}_macos.zip`,
     `checksums.txt`, and
     the `install.sh` one-liner works, with and without `--app`
   - `docker pull ghcr.io/lx-wnk/kontor:latest` succeeds

## Dry-run before tagging (recommended)

Run the snapshot locally before pushing a tag to catch config problems:

```sh
# Install goreleaser if not present
go install github.com/goreleaser/goreleaser/v2@latest
# or: brew install goreleaser/tap/goreleaser

# Validate config (fast, no build)
goreleaser check

# Dry-run WITHOUT Docker (no daemon needed) — builds binaries, archives, checksums
goreleaser release --snapshot --clean --skip=docker

# Full dry-run WITH Docker images (requires a running Docker daemon), no publish
goreleaser release --snapshot --clean
```

The snapshot artifacts land in `dist/`: four archives and `checksums.txt`. In snapshot mode the per-arch Docker images are built but not pushed and the
multi-arch manifest is only assembled on a real (push) release. Check that all four archives and
`checksums.txt` are present before merging the release.

> The snapshot rebuilds the Vue SPA into `server/frontend/dist`, which overwrites the committed
> `.gitkeep`. Restore it before committing anything: `git checkout -- server/frontend/dist/.gitkeep`.

## Rollback

- First put a version that has a tag back into `package.json` on `main`; otherwise the next green CI
  sets the removed tag again
- Remove the tag: `git push origin :v0.1.0` and `git tag -d v0.1.0`
- Delete the GitHub release (draft or published)
- Docker images can be deleted from GHCR package settings

## Security reminder

`kontor serve` binds to `127.0.0.1` only. The Docker run command in all docs publishes
with `-p 127.0.0.1:13120:13120` — never omit the loopback host on the published port. Inside the
container the server is told to bind `0.0.0.0` (`-e KONTOR_HOST=0.0.0.0 -e KONTOR_REMOTES_ENABLED=true`)
so the published loopback port can reach it; this stays private precisely because the host-side
publish is pinned to `127.0.0.1:`. Never pair those env flags with a `-p 0.0.0.0:…` publish.

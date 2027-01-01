# Contributing to kontor

Real-time monitoring dashboard for locally running Claude Code agents. Go 1.27 backend, Vue 3 + TypeScript frontend.

## Prerequisites

| Tool | Install |
|------|---------|
| Go 1.27+ | `brew install go` |
| Task runner | `brew install go-task/tap/go-task` |
| air (hot-reload) | `go install github.com/air-verse/air@latest` |
| Node.js 22+ + pnpm | [pnpm.io/installation](https://pnpm.io/installation) |
| GitHub CLI (`gh`, logged in) — optional | `brew install gh && gh auth login` |

`gh` is needed to open a task's pull request, from the button or, where `git.allowPush` or the project allows it, when the task finishes, and to show the pull request's checks. Without it the task still reaches done and records the error as `pr_error` in its metadata.

**Platform:** macOS and Linux. Windows is unsupported.

Building the macOS desktop shell (`desktop/`) additionally requires Xcode command-line tools (`xcode-select --install`). The tasks fetch the `wails` CLI themselves. See [Desktop shell (macOS)](#desktop-shell-macos) below.

## Setup

```bash
git clone https://github.com/lx-wnk/kontor.git
cd kontor
pnpm install        # frontend dependencies only
```

Go dependencies are fetched automatically on first build. The project uses a Go workspace (`go.work`) with two modules: `./sdk` and `./server`.

## Running the dev server

```bash
task dev
```

Starts the Go backend via `air` (hot-reload on `.go` file changes) and serves the Vue SPA, both on port 13120.

To re-trigger the first-run onboarding flow (e.g. to test it) once you've already completed or skipped it, reset its setting: `kontor settings set onboarding.completed false`. The CLI writes straight to the database and a running server reads its settings once at startup, so restart the server afterwards — otherwise the command reports success and the flow stays hidden.

## Production build

```bash
pnpm build          # build the Vue SPA (embedded into the binary via go:embed)
task build          # compile → bin/kontor
KONTOR_JWT_SECRET=<32+ chars> ./bin/kontor serve
```

Build the SPA **before** the binary — `go:embed` bakes the compiled frontend into `bin/kontor`, so the result is self-contained (no Node.js at runtime). Deploy by copying the binary. End users do not build from source; see [docs/guides/install.md](docs/guides/install.md) for binary and Docker installs.

## Commands

### Backend (Go)

| Command | Description |
|---------|-------------|
| `task dev` | Start with air hot-reload |
| `task build` | Compile production binary → `bin/kontor` |
| `task build:all` | Build the SPA and embed it into the server binary |
| `task build:everything` | `build:all` plus, on macOS, the desktop shell |
| `task dev:desktop` | macOS desktop shell with wails hot-reload (fetches the wails CLI itself) |
| `task test` | Run all tests with race detector |
| `task lint` | Run golangci-lint and the formatter check (sdk, server, every plugin) |
| `task generate` | Run ent schema + tygo TS code generation |
| `go test -tags entgen ./server/internal/db/entgen/ -count=1` | Fallback ent regeneration when `task generate` is unavailable (opt-in via build tag; drops the runtime `Version/Sum` block under the pinned toolchain, restore `runtime.go` by hand) |
| `task fmt` | Format with the same formatter `task lint` checks (sdk, server, plugins) |
| `task changelog:check` | Fail on a repeated release heading or `###` heading within one `CHANGELOG.md` release section |

### Frontend (Vue)

| Command | Description |
|---------|-------------|
| `pnpm build` | Build Vue SPA for production |
| `pnpm test` | Vitest unit tests |
| `pnpm test:e2e` | Playwright end-to-end tests (starts its own server on `:13199`, against a scratch DB under `.e2e/`; also runs in CI as **E2E (Playwright)**). `E2E_APP_PORT=<port>` moves the app server elsewhere; the limiter server takes the port one below, so parallel worktrees can each run their own pair |
| `pnpm icons` | Renders the app, PWA, touch and favicon icons from `public/icon.svg` (the logo); commit the PNGs |
| `pnpm screenshots` | Regenerates the README images in `docs/assets/` from invented demo data (Vite only, every `/api` request answered by fixtures in `tests/screenshots/`) |
| `pnpm typecheck` | vue-tsc type checking |

`playwright.config.ts` starts the E2E server with `KONTOR_RATE_LIMIT_RPS`, which raises the per-IP sustained request rate the server allows (the F-SEC-010 control): the suite drives more requests per second than a human ever will, and on loopback every client shares one bucket. It exists for that suite — unset, which is every other run and every release build, the production default is unchanged — and `tests/e2e/cold-start-rate-limit.spec.ts` deliberately drives a second E2E server without it, so the real limit stays under test.

## Architecture

```
server/cmd/serve/main.go          Go entrypoint (cobra CLI + hand-written DI)
server/internal/api/router.go     Chi router and route registration
server/internal/pipeline/         Task pipeline state machine
server/internal/db/ent/schema/    Ent ORM schemas
sdk/                              dashboard-channel MCP stdio binary (Go module)
src/                              Vue 3 TypeScript SPA
plugins/anthropic-spawner/        Out-of-process Anthropic Messages API binary (own go.mod)
```

### Out-of-process spawner pattern

`plugins/anthropic-spawner/` is its own Go module, built with `GOWORK=off` so that `anthropic-sdk-go` is never imported by the server. The server invokes it through the standard custom-exec contract (stdin: `LLMSpawnArgs` JSON; stdout: `LLMSpawnResult` JSON). A `Stream` flag on `LLMSpawnArgs` selects between a single-shot response (`Spawn`) and server-sent events (`SpawnStream`). New out-of-process spawners follow the same contract.

The server binds exclusively to `127.0.0.1`. Never change this — the server reads sensitive Claude session data.

Frontend path alias: `@/*` maps to `./src/*`.

### Design system

The UI is built from design tokens in `src/styles/tokens.css` (one `[data-theme="…"]` block for each mode of the four original palettes) and the `k-*` component classes in `src/styles/components.css`, which sit in `@layer components` so a Tailwind utility on the same element wins. Use tokens or the Tailwind utilities that alias them (`bg-card`, `text-fg-mute`, `bg-danger-soft`, `text-on-danger`, …), never a hard-coded colour. Gold (`--signal*`) means only "needs you"; each page has one primary action (`k-btn--primary`). Theme ids come from `src/utils/themes.ts`: to add a palette, add its seven colours per mode to `DEV_PALETTES` in `src/utils/palettes.ts`, which derives the tokens and keeps text readable. Only the four original palettes have blocks in `tokens.css`; a new token goes into those blocks and into `paletteTokens`. Icons are named paths in `src/components/ui/icons.ts`, drawn by `AppIcon`. A new page or the dock loads through `defineAsyncComponent`, because the entry chunk has a size budget (`scripts/check-bundle-size.sh`).

### Plan usage hook

The statusline hook (`server/internal/hookscript/kontor-statusline.sh`) is installed by `kontor hooks install`, which writes the script to `<claude config dir>/kontor-hooks/` and sets `statusLine` in Claude's `settings.json` to it. `kontor hooks uninstall` removes the entry again, only when it points at that script; if you chained your own command as described below, uninstall puts that command back as `statusLine.command` instead of deleting it (and leaves the entry alone with a notice when it cannot unpack your chain). Install likewise leaves an owned command it cannot parse untouched and prints the command to set by hand. Claude Code allows a single `statusLine` command, so one you configured yourself is never overwritten: install leaves it in place and prints the entry that chains it, i.e. `statusLine.command` set to `KONTOR_STATUSLINE_CMD='<your command>' '<path to kontor-statusline.sh>'`. The script pipes the payload through that command, so your status bar keeps rendering. It reads Claude's `rate_limits` from stdin and POSTs the sample to `POST /api/hooks/plan-usage` in the background. The pipeline's usage gate reads the in-memory store before each native Claude spawn and blocks when a rate-limit window exceeds its threshold. The hook only fires for interactive sessions — headless `claude -p` does not invoke the statusline command.

Three settings control the gate:

| Setting | Default | Effect |
|---|---|---|
| `usageGate.fiveHourPct` | 90 | Block spawns when the 5-hour window is at or above this percentage. |
| `usageGate.sevenDayPct` | 95 | Block spawns when the 7-day window is at or above this percentage. |
| `usageGate.staleMinutes` | 15 | **UI only.** Marks the Plan Usage widget row as visually stale after this many minutes without a fresh sample. Does **not** affect the spawn gate — a sample older than `staleMinutes` still gates spawns when its usage percentage exceeds the threshold. |

### Adding a provider

For a CLI that writes file-per-session JSONL, add a descriptor YAML under `server/internal/provider/providers/` (or ship one via `KONTOR_PROVIDER_DIR`) — no Go code is needed. The descriptor declares the exe names, config dir, session glob, token/model/cost field-paths, and the token aggregation mode (`cumulative` or `perMessage`).

IDE-embedded tools (Cursor, Copilot-in-VSCode, Windsurf) don't write file-per-session JSONL, so they need a Go `Adapter` (source `custom:<id>`) instead — not yet implemented.

### Desktop shell (macOS)

`desktop/` is its own Go module (wails v2) that wraps the dashboard server in a native WKWebView window. It is `//go:build darwin`-gated — the module does not build on other platforms; a `main_other.go` stub keeps `go build ./...` and CI green off macOS. Build and run it for a dev smoke (requires Go 1.27 + Xcode command-line tools, no `wails` CLI needed):

```bash
task desktop:run        # or: task build:desktop  (writes bin/kontor-desktop)
```

Three non-obvious build requirements the `desktop:*` tasks encapsulate — a bare `cd desktop && go build .` runs but produces a broken app:

- **`-tags production`** — without a `production` or `dev` build tag, wails compiles a fallback that errors at runtime (`Wails applications will not build without the correct build tags`).
- **`-ldflags "-extldflags '-framework UniformTypeIdentifiers'"`** — wails v2 references `UTType` on the macOS 15 SDK; a plain `go build` fails to link it (`Undefined symbols: _OBJC_CLASS_$_UTType`).
- **the SPA must be built first** (`task build:frontend`) — the shell starts the dashboard server in-process, and that server (not the shell) embeds and serves `server/frontend/dist` via `go:embed`; an empty dist makes the webview hit a `/` → `./` redirect loop instead of the app.

`task dev:desktop` (wails hot-reload) and the tasks that produce a `.app`/`.dmg` bundle (`task desktop:dist` / `task desktop:dmg` / `task desktop:release`) use the `wails` CLI. They run it with `go run` in the version `desktop/go.mod` pins, so there is nothing to install and an older `wails` on your machine is ignored. See [docs/desktop-distribution.md](docs/desktop-distribution.md) for packaging plus the full signing and notarization steps. For day-to-day rebuilds, `task desktop:bundle` swaps a fresh binary into that `.app` and signs it with a stable identity so macOS privacy grants survive — setup in [docs/code-signing.md](docs/code-signing.md).

### CI matrices and the Go toolchain

Two single sources feed CI, so neither has to be edited per module:

- **`.go-version`** pins the toolchain for every `setup-go` step in `ci.yml` and `release.yml`. A Go patch bump is a one-line change here, and nothing else moves. `.go-version` is also read by `goenv`/`asdf` if you use one locally.

  The `go` directives in `go.work` and the individual `go.mod` files stay at `go 1.27.0` (the minor release with a `.0`, never a later patch): they are *minimum language requirements*, not the build pin. Go orders the bare `go 1.27` *before* `go 1.27.0`, so as soon as one dependency declares `go 1.27.0`, `go mod tidy` rewrites a bare `go 1.27` — which is why the `.0` form is the one CI checks for. Raise one only when a module genuinely starts requiring a newer language version — never for a security patch. `govulncheck` evaluates the standard library of the toolchain in use, not the directive, so `.go-version` is what governs stdlib CVEs.

  Do not delete a `go` directive to "clean up": without one the language level falls back to 1.16, the stricter `go.sum` rules no longer apply and the build breaks — and the next `go mod tidy` writes the directive back with the full patch version of whatever toolchain you happen to run.

  Watch for a `toolchain` line appearing in a `go.mod` after a `go get`: the go command adds one whenever it raises the `go` version. That would reintroduce a second, competing toolchain pin next to `.go-version`. Drop it and keep the pin in one place.

  Both rules are enforced: the `Matrix` job's **Toolchain consistency** step fails the build if any `go.mod` (or `go.work`) drifts from the minor version in `.go-version`, or if a `toolchain` directive shows up. Go itself offers no way to inherit the directive — `go.work`'s own `go` line only governs how `go.work` is parsed, and a module has to stand alone for consumers who have no workspace — so consistency is checked rather than derived.
- **The `matrix` job** at the top of `ci.yml` holds the module lists — `WORKSPACE_MODULES` and `PLUGINS` — and every other job's matrix derives from its outputs. **Adding a plugin means adding it to `PLUGINS`, and nothing else**: the test, lint, security and build jobs all follow. The security list is computed from the other two, so it can no longer drift out of sync (it once did, and `plugins/oauthkit` went unscanned as a result).

  These lists cannot be workflow-level `env:` variables: GitHub does not expose the `env` context to `strategy.matrix` (allowed there: `github`, `needs`, `vars`, `inputs`), so they have to travel as job outputs.

  The build job skips any plugin without a `package main` — a shared library such as `plugins/oauthkit` is tested, linted and vulnerability-scanned, but has no binary to build.

  A pull request runs the plugin jobs and the macOS job (**Desktop Shell Build**) only when it touches what they build; the `touched` calls in that job list the paths. Otherwise they show as skipped, which blocks nothing. On `main` they always run.

## Pull Request Process

1. Branch from `main`, or from `prep/X.Y.Z` for work that belongs in a later version (see [Preparing later versions](#preparing-later-versions)).
2. Use feature branch naming: `feat/<short-description>`.
3. Before submitting, verify:
   - `task test` passes (race detector included)
   - `task lint` passes
   - `pnpm typecheck` passes
   - `task changelog:check` passes — add `CHANGELOG.md` entries to the existing `### Added` / `### Changed` / `### Fixed` subsections under `[Unreleased]`, never a second copy of a heading
4. Write a clear PR description explaining what changed and why.

## Preparing later versions

A release ships everything on `main`, so work for a later version waits on `prep/X.Y.Z`, one branch per
version. Each one contains the version before it: `main` → `prep/0.5.0` → `prep/0.6.0` → and so on. CI runs
on pull requests against them, not on pushes; only `main` is ever tagged.

- **Pull requests** branch from the prep branch and target it. Their changelog entries go under
  `## [X.Y.Z] - unreleased`, a section above `[Unreleased]`, so a merge never mixes them into the release before.
- **Changes on `main`, or on an earlier version, move up by merge commit**, never by a squashed pull request:
  Git would not see them as merged and would report the same conflicts again. Do it when you need the change or
  your pull request conflicts, not after every merge: each push to an open pull request is a full CI run.

  ```bash
  git fetch origin && git switch prep/0.5.0 && git merge --ff-only origin/prep/0.5.0
  git merge origin/main && git push origin prep/0.5.0    # then prep/0.5.0 into prep/0.6.0, and so on
  ```

- **When the version before it is out:**
  1. Merge or retarget every open pull request against `prep/X.Y.Z`: GitHub deletes the branch after the merge.
  2. Merge `main` into it, move its changelog entries into `[Unreleased]`, remove its own section, and run
     `task release:prepare -- X.Y.Z` (or `X.Y.Z-rc.1`).
  3. Merge it up into the next prep branch, then open the pull request `prep/X.Y.Z` → `main`. It is squashed
     into one commit, and merging it is the release.
  4. `main` now holds the same files under a commit the next prep branch does not know. When
     `git diff <last commit of prep/X.Y.Z> origin/main` is empty, record it there with
     `git merge -s ours origin/main`, before anything else lands on `main`.

## Releasing

1. `task release:prepare -- 0.2.0` turns `[Unreleased]` in `CHANGELOG.md` into
   `[0.2.0] - <today>`, opens a new empty `[Unreleased]` and sets the version in
   `package.json`, `channel/package.json` and `desktop/wails.json`. Read the section: it
   becomes the GitHub release notes and the "What is new" text users see in
   the update dialog. `task release:notes -- 0.2.0` prints it as it will ship;
   a section over 120000 bytes ships cut at the last whole entry, with a link to
   the full `CHANGELOG.md` (GitHub caps a release body at 125000 characters).
2. Merge that change to `main`. **The merge is the release:** once CI is green on `main`,
   `.github/workflows/tag.yml` tags the commit with the version in `package.json` and
   starts the release. It does nothing while that version already has a tag. A macOS job that
   got no runner does not hold the release back; any other red job fails the **Tag** workflow.
3. `.github/workflows/release.yml` runs `scripts/release-notes.sh` first and stops
   when the tag has no section, then GoReleaser builds the archives,
   `checksums.txt` and the Docker image. Running dashboards see
   the release within a day; installer copies and the signed macOS app can update themselves from it.

### Release candidates

A release candidate leaves `CHANGELOG.md` alone:

1. `task release:notes -- 0.4.0-rc.1` prints what will ship: a version with a
   pre-release suffix and no section of its own ships `[Unreleased]`, and fails
   when it is empty.
2. `task release:prepare -- 0.4.0-rc.1` sets the version in `package.json`, nothing else.
   Merging it to `main` tags and releases it, as above. GoReleaser marks the GitHub release as a pre-release, so `releases/latest`, the
   one-liner and `Kontor.dmg` stay on the last full release, and the Docker
   image gets only its version tag, not `latest`. Dashboards with
   **Beta: release candidates** (`updates.prerelease`) on are offered it.
3. Further candidates are `-rc.2`, `-rc.3`: identifiers compare as numbers, so
   `-rc.10` follows `-rc.9`.
4. For the final release, run the steps above: `task release:prepare -- 0.4.0`,
   then merge. Dashboards on a candidate are offered it on either
   channel.

## Commit Convention

Follow [Conventional Commits](https://www.conventionalcommits.org/):

```
feat: add worktree cleanup on task cancel
fix: correct SSE reconnect delay after server restart
refactor: extract cost estimation into shared util
```

All commit messages must be written in English.

## Code Guidelines

- Keep functions small and focused on a single responsibility.
- Every constant or validation rule used in more than one place lives in exactly one canonical location — do not duplicate.
- Server must never bind to `0.0.0.0`.
- New side effects (metrics, notifications, new channels) → add optional callback to the relevant Options struct, wire in `server/cmd/serve/`. Do not import side-effect modules from inside `server/internal/pipeline/`.

## Reporting Issues

Use [GitHub Issues](https://github.com/lx-wnk/kontor/issues/new/choose) to report bugs or request features.

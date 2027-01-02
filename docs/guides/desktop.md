# Desktop app (macOS)

A native macOS shell (`desktop/`, [wails](https://wails.io) v2) wraps the same dashboard as one binary — no separate server process, no sidecar. It starts the dashboard HTTP server in-process on `127.0.0.1:13120` and opens a native WKWebView window pointed at it, so it's the identical Vue SPA you get in a browser tab, just packaged as an app. Other platforms keep running `kontor serve` in a browser; the desktop shell is macOS-only.

Install the released app from `Kontor.dmg`, see the [install guide](install.md#desktop-app-macos).
Every release attaches it, plus `Kontor_<version>_macos.zip` for `install.sh --app`.

Build and run it for a smoke test (requires macOS + Xcode command-line tools; no `wails` CLI needed for this):

```bash
task desktop:run
```

That builds the SPA, embeds it, and links the shell with the wails production tag and the `UniformTypeIdentifiers` framework (a plain `go build` omits both — see [CONTRIBUTING.md](../../CONTRIBUTING.md#desktop-shell-macos)), then launches the window.

An unsigned `.app`/`.dmg` build (`task desktop:dist` / `task desktop:dmg`), the release DMG and zip
(`task desktop:release`), plus the full signing and
notarization steps are documented in [desktop-distribution.md](../desktop-distribution.md).
`task desktop:bundle` re-signs a rebuilt `.app` with a stable local identity so macOS privacy grants
survive rebuilds ([code-signing.md](../code-signing.md)). Opened from Finder, the app inherits no
shell `CLAUDE_CONFIG_DIR`; set `claude.configDir` in Settings to point it at a non-default Claude
config directory (applies after a restart).

Finder also starts the app with launchd's minimal `PATH` (`/usr/bin:/bin:/usr/sbin:/sbin`), which
would hide `claude`, `gh`, `npx` and other CLIs you installed elsewhere. At startup the app runs your
login shell (`$SHELL` if it is an absolute path, else `/bin/zsh`) once as `-l -i -c` and puts that
shell's `PATH` in front of its own, so every CLI the server starts is found as in a terminal. Your
login and rc files (`~/.zprofile`, `~/.zshrc`, …) therefore run once at each launch, before the window
opens: usually well under a second, at most 5 s. Only when the shell runs into that limit are it and
every process it started stopped; a background job your rc files start and leave running keeps
running, as it would after a terminal login. Whatever they do runs as Kontor, so a macOS permission
prompt (for example access to Documents) or a password-manager dialog can appear at launch. If the
shell fails, times out or prints no absolute `PATH`, the app instead appends whichever of `~/.local/bin`,
`~/.claude/local`, `/opt/homebrew/bin` and `/usr/local/bin` exist, and logs one line. `kontor serve`
started from a terminal is unchanged. See [Troubleshooting](troubleshooting.md#the-claude-cli-is-not-found).

## Window size and scaling

The layout is designed for a 1400×900 point window. A smaller window zooms the whole page out to fit
(WKWebView `pageZoom`, the same as Cmd-minus in a browser, so layout, `vh` units and clicks stay
consistent), down to 65%. The content area cannot shrink below the size that 65% still fits
(910×585 points), so nothing is cut off; a larger window keeps 100%. The constants live in
`desktop/window_darwin.go`. Inside the page, a workspace grid fits its first nine rows into the
visible height; rows past nine scroll.

macOS remembers the window's size and position between launches (`setFrameAutosaveName`, stored as
`NSWindow Frame KontorMainWindow` in the `com.lxwnk.kontor` defaults) and keeps a restored window on
the attached screens; the very first launch shrinks the default size into the screen's visible area. `defaults delete com.lxwnk.kontor "NSWindow Frame KontorMainWindow"` resets it.

## Links and notifications

Links that open a new window (web pages, mail, *Open in editor* with VS Code or Cursor) open in your default browser or
the app that handles them. `file:` links never open.

[Notifications](notifications.md#where) *On this computer* carry Kontor's name and icon. The binary without a bundle
(`task desktop:run`) uses `osascript` instead, because macOS shows notifications only for an app bundle.

## Log file

Opened from Finder, the app writes its log to `~/Library/Logs/Kontor/kontor.log` (readable only by you). A log over
5 MB is moved to `kontor.log.1` at the next launch, which replaces the one before. Started from a terminal, the app logs there instead.

## Updates

The app updates itself from the dialog described under [Updating](install.md#updating)
(`server/internal/update/app.go`). It unpacks the release zip into a hidden `.kontor-update-*` folder next to
the app, runs `codesign --verify --deep --strict` with the designated requirement of the running app
(`codesign -d -r-`), and swaps the two by renaming; if that fails, the old app is put back. Then the
server shuts down, the app ends, and a small helper opens the new one. An ad-hoc signed build names no
certificate, so it cannot update itself.

## Manual smoke checklist

Real Mac:

1. The webview loads the dashboard (not a blank page) — it fetches the SPA and `/api/*` from `http://127.0.0.1:13120`, so the redirect landed on the loopback origin.
2. A mutating action (spawn an agent, create a task, answer a question) succeeds with no `403`.
3. No App Transport Security block appears in Console.app.
4. Shrinking the window scales the page down without cutting anything off; quitting and reopening restores the last size and position.
5. After entering and leaving fullscreen, the window still cannot shrink below the minimum size.
6. A GitHub link opens in the default browser, and the window keeps its page.
7. In the `.app`, *Send a test* under Settings › General › Notifications asks for permission once, then shows Kontor's icon, also while the window is in front. After switching it off in System Settings, a test fails with a sentence that names that page.
8. A signed older `.app` in `/Applications` updates itself: *Update and restart* ends the app and opens the new version once, without a permission prompt or an "app is damaged" message, and `/Applications` holds no `.kontor-update-*` folder.
9. Deleting a schedule asks first: *Cancel* keeps it, *OK* deletes it.
10. *Choose folders…* under Settings › Agents › Projects › *Add projects…* opens the folder dialog in the window at once and takes several folders; cancelling it adds nothing. From a browser tab on the same Kontor it brings the app to the front.

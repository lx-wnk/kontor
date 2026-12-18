# Distributing the macOS desktop shell

How to package `desktop/` (the wails v2 shell, see [CONTRIBUTING.md](../CONTRIBUTING.md#desktop-shell-macos))
into a `.app` bundle and `.dmg` for distribution, and how to sign + notarize that artifact so
Gatekeeper accepts it without a warning.

This is a separate, later step from `task desktop:run` / `task build:desktop`, which produce a bare
Mach-O binary for local dev smoke-testing only — not something you'd hand to another Mac.

## Prerequisites

| Tool | Install | Needed for |
|------|---------|-------------|
| Xcode command-line tools | `xcode-select --install` | both dev build and packaging |
| wails CLI, the version `desktop/go.mod` pins (v2.17.2) | `go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.2` | `task desktop:dist`, `task desktop:release` |
| `hdiutil` | pre-installed on macOS | `task desktop:dmg` |

Run `wails doctor` after installing the CLI to confirm your toolchain is ready.

## Building the unsigned artifact

```sh
export PATH="$PATH:$(go env GOPATH)/bin"   # so `wails` is on PATH
task desktop:dist   # -> bin/Kontor.app
task desktop:dmg    # -> bin/Kontor.dmg (chains desktop:dist)
```

`desktop:dist` runs `wails build` (reading `desktop/wails.json` and `desktop/build/darwin/Info.plist`)
with the same `-tags production` and `-ldflags "-extldflags '-framework UniformTypeIdentifiers'"`
that `build:desktop` already uses for the raw-binary smoke build, so both paths link identically.
It also rebuilds the `bin/kontor` CLI from the same frontend build, so the CLI never lags behind the app.
`desktop:dmg` packages the resulting bundle into a plain read-only DMG via `hdiutil create` — no
`create-dmg` or other third-party tool required.

Both artifacts are **unsigned**; `desktop:release` below signs them.

## The release assets

`task desktop:release` builds what every GitHub release ships. It runs `desktop:dist` as a universal
build (`DESKTOP_PLATFORM=darwin/universal`, Apple silicon and Intel in one bundle) and signs it:

- With `KONTOR_DEVELOPER_ID` set (the release workflow sets it when the secrets below exist): a
  Developer ID signature with the hardened runtime and `desktop/build/darwin/entitlements.plist`,
  then notarization with `xcrun notarytool` and the ticket stapled to the app.
- Without it: an ad-hoc signature (`codesign --sign -`, because Apple silicon refuses to run
  unsigned code at all).

It then packs the app twice:

- `bin/Kontor.dmg`: the app next to an `Applications` link, to drag it across. The name carries no
  version, so `https://github.com/lx-wnk/kontor/releases/latest/download/Kontor.dmg` always points
  at the newest release. With a Developer ID, the DMG is signed, notarized and stapled as well.
- `bin/Kontor_<version>_macos.zip` (`ditto`), which `install.sh --app` downloads, checks and
  unpacks into `/Applications`.

The `desktop` job in `.github/workflows/release.yml` (`desktop-release.yml`, with an Intel fallback)
runs it on a macOS runner while GoReleaser's release is still a draft, uploads both files, and
appends their sha256 to the release's `checksums.txt`; then `publish` makes the release public.
The CI `desktop-build` job runs the same task, ad-hoc signed, on every pull request and uploads
both as the `Kontor-macos` workflow artifact.

## Developer ID signing and notarization

A notarized app opens on the first try after a browser download. An ad-hoc signed one does not:
the download is quarantined, and Gatekeeper shows "Kontor" Not Opened until the user allows it (next
section). It takes a paid Apple Developer Program membership. One Developer ID Application
certificate signs any number of apps, so a certificate the account already has for another app works.

Set these repository secrets (Settings › Secrets and variables › Actions). The release workflow
signs and notarizes only when `MACOS_CERT_P12` exists; without it the release stays ad-hoc signed
and the job prints a warning.

| Secret | Value |
| --- | --- |
| `MACOS_CERT_P12` | The **Developer ID Application** certificate with its private key, exported from Keychain Access (My Certificates › Export, `.p12`), as base64: `base64 -i cert.p12 \| pbcopy` |
| `MACOS_CERT_PASSWORD` | The password chosen for that export |
| `APPLE_NOTARY_KEY` | An App Store Connect API key (Users and Access › Integrations › App Store Connect API › Team Keys, role Developer): the contents of the downloaded `AuthKey_<id>.p8` |
| `APPLE_NOTARY_KEY_ID` | That key's ID |
| `APPLE_NOTARY_ISSUER_ID` | The Issuer ID shown above the key list |

Only the account holder can create a Developer ID certificate, and its private key exists only on
the Mac that requested it: export it there. An API key needs no Apple ID password or two-factor
prompt in CI and can be revoked on its own.

To sign and notarize locally, import the certificate into the login keychain and run:

```sh
export KONTOR_DEVELOPER_ID='Developer ID Application: Your Name (TEAMID)'
export KONTOR_NOTARY_KEY=~/keys/AuthKey_XXXX.p8 KONTOR_NOTARY_KEY_ID=XXXX KONTOR_NOTARY_ISSUER=<issuer uuid>
task desktop:release
```

The task refuses to start when `KONTOR_DEVELOPER_ID` is set without the three notary variables: a
signed app without a ticket is still blocked. After stapling it checks the app with
`spctl --assess` and both files with `xcrun stapler validate`. When Apple rejects a submission,
`xcrun notarytool log <submission-id> --key … --key-id … --issuer …` shows why.

`desktop/build/darwin/entitlements.plist` grants what the hardened runtime would otherwise refuse
the webview (JIT, unsigned executable memory) plus loopback client and server for the in-process
dashboard server. If a notarized build fails library validation for a dependency, add
`com.apple.security.cs.disable-library-validation` then; it is left out because it widens what
code the process may load.

## The Gatekeeper caveat (ad-hoc signed app)

A release built without the secrets above, a locally built app or a pull-request artifact is ad-hoc
signed. A copy downloaded with a browser hits "Kontor" Not Opened ("Apple could not verify…"). To
allow it once:

1. Open `Kontor.app` and dismiss the dialog with **Done**.
2. In System Settings › Privacy & Security, choose **Open Anyway** next to the Kontor message.
3. Confirm **Open** in the dialog that appears.

On macOS versions before 15 (Sequoia), Control-clicking the app and choosing **Open** does the
same. `xattr -dr com.apple.quarantine Kontor.app` removes the flag without any dialog, and
`install.sh` downloads with curl, which sets no quarantine flag at all.

## Files involved

- `desktop/wails.json` — wails v2 project config (bundle name, output filename, build tags)
- `desktop/build/darwin/Info.plist` — `Info.plist` template rendered into the bundle by `wails build`
- `desktop/build/darwin/entitlements.plist` — hardened-runtime entitlements for the signing step above
- `Taskfile.yml` — `desktop:dist` / `desktop:dmg` / `desktop:release` / `desktop:notarize` tasks
- `.github/workflows/desktop-release.yml` — imports the certificate from the secrets and attaches the app to the release

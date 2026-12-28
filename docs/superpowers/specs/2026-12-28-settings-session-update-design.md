# Settings, session view and in-app update

Approved on 2026-12-28 with the click dummy beside this file (`2026-12-28-settings-session-update-dummy.html`).
The dummy is the reference for layout, order and wording; Kontor's own components and tokens are used to build it.

## Why

- Settings are one long scroll page per section. Creating and editing projects is cumbersome: one at a time, folders typed as text, a save button per row.
- The session panel in Fleet is 400px wide, repeats itself and gives the conversation less room than its details.
- The update hint leads somewhere into the settings and from there to GitHub.

## What is built

**Settings (stream P).** Settings fill the window beside the sidebar instead of a dialog. The left list names every group under its
section, with a search; the right side shows exactly one group. Old section ids and `openSettings(...)` keep working.
Projects: a list; *Add projects…* is a two-step dialog (tick folders of past sessions or choose some in the system's folder
dialog; then check names, one project per folder or all in one). A project opens with the tabs General, Folders and Pipeline and
one save bar for everything. Typing a path stays possible where the system has no folder dialog (Docker, a remote browser).

**Session view (stream S).** Opening a session in Fleet gives it the page: a narrow list of sessions, the conversation with the
composer in the middle, facts on the right (hidden behind a button when narrow). One header with state, badges and bordered
actions. Tool calls are grouped and folded, subagents are one folded block, a pending permission or question stands at the end of
the conversation. No nested scroll boxes, no fact shown twice.

**Update (stream U).** The update badge and Settings › Updates open one dialog: what is new, *Skip this version*, *Later*,
*Update and restart*; then progress (download, check, install) and the restart. The macOS app replaces itself: download the
release's app archive, check it against `checksums.txt` and against the code signing requirement of the running app, swap the
bundle, start the new one. Where Kontor cannot replace itself (Homebrew, Docker, source build, app not writable or run from the
disk image) the dialog says what to do instead.

## Limits

- No rollback to an earlier version, no silent or automatic installation.
- No new settings beyond the skipped version.
- The server keeps binding to 127.0.0.1; the folder dialog opens only on the computer Kontor runs on, only for a same-origin request.

## Approaches considered

- Settings as a dialog with one group per page: less room for projects, and dialogs on top of a dialog. Rejected.
- Project editing in a side panel: too narrow for folders and stages. Rejected.
- Sparkle for app updates: a second framework and appcast to sign and host, for something the existing release check already knows. Rejected.

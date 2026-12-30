# Writing an own tile

The code is markup, one `<style>` and one `<script>`. The script runs in a worker without a page:
there is no `document`. It returns HTML, and Kontor draws it in a closed frame. A tile can show
things and react to clicks, nothing else.

- No network: no fetch, no CDN, no external image, font or script. Inline everything; images as `data:`.
- Drawn are plain HTML and SVG elements with their styles. Links, forms, inputs, frames, `<use>`, `on…`
  attributes and scripts in the returned HTML are left out.
- No storage: what a script keeps in variables is gone after a reload.
- It cannot change anything in Kontor. If the user wants buttons that act, say that a tile only shows.

## Data

Kontor sends the data the tile lists in `reads`, at the start and about every 30 seconds. What the
function returns replaces everything shown; until then the markup outside the script is visible:

```html
<p>Loading…</p>
<script>
const { html } = kontor
let all = false
function draw(data) {
  if (!data.tasks) return html`<p>${data.errors.tasks}</p>`
  const tasks = data.tasks.filter(t => all || t.needsUser)
  return html`<h2>Tasks</h2>
    <button data-action="toggle">${all ? 'All' : 'Waiting'}</button>
    <ul>${tasks.map(t => html`<li>${t.title}</li>`)}</ul>`
}
kontor.onData(draw)
kontor.onAction((action, data) => { all = !all; return draw(data) })
</script>
```

- `kontor.html` escapes every value put into it, except other `kontor.html` pieces, and joins lists. Always
  use it: titles can hold anything.
- `kontor.onAction(fn)` gets the `data-action` of what was clicked, and the latest data. Use a `<button>`, so that it works by keyboard.
- `kontor.show(html)` draws outside of these two.

A source that could not be read is missing in `data`, and `data.errors[name]` says why. Handle that.

| `reads` | `data.<name>` |
| --- | --- |
| `agents` | Running sessions, a list: `sessionId`, `sessionTitle`, `projectName`, `projectId`, `status` (`active`, `waiting`, `idle`, `finished`), `waitingFor`, `currentAction`, `model`, `costEstimate` (USD), `uptime` (seconds), `lastActivity`, `tokenUsage` |
| `tasks` | Pipeline tasks, a list: `id`, `title`, `slug`, `projectId`, `currentStage` (`backlog` … `done`, `cancelled`), `needsUser`, `waitReason`, `failReason`, `priority`, `createdAt`, `updatedAt`, `draftPrUrl`, `outcome` |
| `projects` | A list: `id`, `name`, `slug`, `color` |
| `schedules` | A list: `id`, `name`, `enabled`, `human`, `nextRunAt`, `lastRunAt`, `projectId` |
| `costs` | The last 30 days: `totalUsd`, `byDay` (`day`, `model`, `costUsd`), `byWeek`, `byModel`, `byProject` (`projectName`, `costUsd`); `costUnknown` means that a price is missing |
| `limits` | `accounts`: per account `fiveHour` and `sevenDay`, each with `usedPct` and `resetsAt` |
| `github` | `repos`, a list: `repo`, `pullRequests` and `issues` (`number`, `title`, `author`, `url`, `updatedAt`, `involvement`; pull requests also `draft`, `checks.state`, `reviewState`) |
| `calendar` | Today and tomorrow: `connected`, `events` (`title`, `calendar`, `start`, `end`, `allDay`) |

Ask only for what the tile shows. The user sees the list before approving, and a short list is easier to approve.

## Looks

The page has Kontor's font, background, text colour, padding and buttons already. Use the theme's CSS variables,
so that the tile follows light, dark and every palette: `--ink`, `--ink-soft`, `--ink-mute` for text,
`--surface-1` to `--surface-3`, `--line`, `--brick` (accent), `--patina` (good), `--signal` (waits),
`--danger`, `--info`, each of the last five also with `-soft` for backgrounds.
The tile gets its own frame and border from Kontor: draw neither. Show the title yourself, small.
It is resized freely, so use flexible widths, and let long lists scroll.

## Rules

- No endless loops and no fast timers. Code that does not answer for 10 seconds is stopped.
- To change a tile, read its code with `get_own_tile`, keep what the user did not ask to change, and pass the whole new code.

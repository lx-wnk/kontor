Kontor is the office where every agent's traffic comes in: local sessions, remote-control sessions, cloud sessions, pipelines, pull requests. The UI is a calm, dense control room at night: navy ground, brick walls, patina roofs, and one lit hatch for what needs you. Build every screen from these tokens and components; when something is missing, extend the system here first.

## Content

- **Voice:** plain, short, factual. Say what is true and what to do next. "GitHub refused the token (401). Run `gh auth login`, then Re-check." Not "Oops! Something went wrong."
- **Person:** address the user as "you"; Kontor speaks of itself by name, never "we". "Kontor tracks every repository you are involved in."
- **Case:** sentence case everywhere, including buttons, titles and nav ("Cloud sessions", "New agent"). Uppercase only through the `label` style for nav groups and status-bar keys.
- **Language:** the UI is English. Product names keep their spelling: Kontor, Zentrale, Claude Code, GitHub.
- **Numbers:** in `mono` with tabular figures; thousands separated ("4,832.7M", "$2,108.20"); relative times ("2 min ago") in `small`.
- **No emoji, no decorative glyphs** (◎ ▦ ☁ ⚙ 🧠 🔌) anywhere in the UI. Icons come from one set (see Iconography).
- **Labels are words, never keys:** "Exclude repositories", not `github.exclude`. A raw key may appear only under Settings › Advanced, in `mono`, next to its label.
- **Empty states** say why it is empty and the one action that fills it: "No agents running. Start one with New agent or in any terminal."

## Color

- Ground and surfaces: `bg` for the app ground, `surface-1` for panels, cards, sidebar and dialogs, `surface-2` inside them (inputs, hover, nested), `surface-3` for pressed and selected. In dark mode depth comes from lighter surfaces, never shadows.
- Lines are alpha (`line`, `line-strong`) so they sit right on every surface. Group with space first; use a line only where space can't separate.
- Text: `ink` for primary text, `ink-soft` for secondary, `ink-mute` for meta and placeholders. All three pass 4.5:1 on `bg` and every surface in every theme.
- **Meaning is fixed, one colour per job:**
  - `brick` (brand): where you are — the current nav marker, a selected chip, the logo. Never a status, never a button fill.
  - `patina`: live and working, success, connected.
  - `signal` / `signal-fill`: needs you — waiting agents, approvals, questions, review requests. Nothing else is gold.
  - `danger`: failed and destructive, always with an icon or a word.
  - `info`: links, neutral notices and the focus ring.
- **Palettes:** Kontor (navy, the default) plus Graphite (neutral grey, violet marker), Forest (green-black, copper marker) and Plum (aubergine, orchid marker), each in dark and light: the themes `dark`, `light`, `graphite-dark`, `graphite-light`, `forest-dark`, `forest-light`, `plum-dark`, `plum-light`. A palette changes the grounds, the inks and each role's tint; the token names and their jobs stay the same, so `brick` means "where you are" in every palette even where it is not brick-coloured. Every theme passes the same contrast bars (ink 11:1, ink-soft 7:1, every other text colour 4.5:1 on all four grounds).
- The primary action is an `ink` fill with `on-ink` text: the highest-contrast thing on the screen, without a hue.
- Status colours always come with a word or icon, so the UI works without colour.

## Type

- Set UI text in IBM Plex Sans (`sans`), numbers and code in IBM Plex Mono (`mono`). The app self-hosts both (no Google Fonts requests at runtime).
- Seven text styles and two data styles. No other sizes: `display` (one number or headline per screen), `title` (page and dialog titles), `heading` (sections, cards), `body`, `body-strong`, `small`, `label`; `mono`, `mono-small`.
- Sizes are in rem, so they follow the user's font size.

## Space, size, radius

- Spacing scale: `space-4`, `space-8`, `space-16`, `space-24`, `space-32`, `space-48`. Nothing in between.
- About three values per screen: `space-8` inside a group, `space-16` default, `space-24` or `space-32` between groups. Space inside a group is always smaller than space between groups.
- Controls are 32px (`size-control`), compact ones 24px (`size-control-sm`); icons 16px (`size-icon`).
- Radii: `radius-sm` (badges, kbd), `radius-md` (buttons, inputs, rows, nav), `radius-lg` (cards), `radius-xl` (dialogs), `radius-full` (dots, pills, toggles). Nested corners: inner radius = outer radius − padding.

## Layout

- The shell is exactly `100dvh`: sidebar (`size-rail` 56px collapsed, `size-sidebar` 232px pinned), topbar (`size-topbar`), content, status bar (`size-statusbar`). **The document never scrolls**; only the content pane and lists inside it do. Portals (toasts, popovers) are fixed and never add height.
- Topbar: page title (`title`) left, the page's one primary action right.
- One primary action per screen. Advanced options are hidden until needed.
- Agents, sessions and runs are always the same `AgentRow`, whatever they run on: the "where" label (This Mac, Remote control, Cloud, a spawner) is the only difference.

## Motion

- 120 ms ease for hover and state changes; 200 ms for dialogs and drawers entering. No bounces, no looping animation except the working dot.
- Under `prefers-reduced-motion: reduce` everything snaps.

## States

- Hover: one step lighter surface (`surface-2`). Pressed and selected: `surface-3`.
- Focus: 2px `focus` ring with a 2px offset on every interactive element, at least 3:1 on every surface in both themes.
- Disabled: 45% opacity, `not-allowed` cursor, and a reason nearby when it isn't obvious.
- Busy: keep the label, add "…", disable.

## Iconography

- One set: Lucide (ISC licence), 24px grid drawn at 16px, stroke 1.75, round caps, `currentColor`. In the app use `lucide-vue-next`; the previews here inline the same geometry.
- Every nav item, every "where" label and every notice has an icon; buttons may.
- The mark (`assets/Logos/kontor-mark.svg`) is the only illustration. Don't redraw it, recolour it or put it on a coloured block.

## Information architecture

- **Sidebar:** Monitor (Zentrale, Fleet, GitHub) · Build (Pipeline, Schedules) · Insights · your pages · footer: History, Settings. "Dashboard" becomes **Fleet**: local, remote-control and cloud sessions in one list with filter chips.
- **Settings** has five sections instead of 22: General (appearance, notifications, updates, setup), Agents (spawners and providers, projects, system prompts, pipeline), Integrations (GitHub, Obsidian, tracker, Claude Code hooks, plugins, applications, memory), Access (MCP keys, grants, saved permissions, remotes), Advanced (server keys, preview features, restart). The read-only Registry folds into the section it lists; Workflow patterns move to Insights.
- **Setup wizard:** a stepper with automatic checks: Claude Code → Connect Kontor → Hooks for terminal sessions → GitHub (optional) → Done. It re-checks on its own and never shows more than one current step.

---
name: app-quality-rules
trigger: when building or reviewing UI (CSS, layout, spacing, dark mode, mobile), forms, uploads, auth, onboarding, or doing a pre-release check; keywords "design rules", "spacing", "dvh", "upload", "security check", "Hick's law"
---

# App quality rules (2026-12-16)

Source: ten short creator videos (timbuildingapps, charles.unemployed, designmotionhq, lucablancom) reviewed 2026-12-16. Rules of thumb, verify before applying.

## UI craft
- Nested rounded corners: inner radius = outer radius − padding.
- Borders: prefer alpha colours (`rgb(0 0 0 / 0.12)`) over solid hex so they blend on any surface.
- Palettes in OKLCH, not HSL (equal lightness looks equal). Gradients: `linear-gradient(90deg in oklch, …)` so the middle does not go grey.
- Icon stroke width matches the weight of the text beside it.
- Horizontal scrollers/carousels: fade edges with `mask: linear-gradient(90deg, transparent, black 15% 85%, transparent)`.
- Icon swaps: blur the outgoing icon while it fades (`filter: blur(4px)`).
- Dark mode: show depth with lighter surfaces, not shadows.
- Full-height layouts: `100dvh` (`h-dvh`), never `100vh` (breaks in mobile Safari).
- Product shots on white: `mix-blend-mode: multiply`.
- Nav/tab rows: no dead gaps between hover targets; give each gap to the neighbouring item so hover does not blink.

## Spacing
- One scale: 4, 8, 16, 24, 32, 48. No 13/15/19.
- Space inside a group < space between groups (e.g. 8px label↔field, 32px between sections); grouping replaces dividers.
- About three spacing values per screen (tight / default / section, e.g. 8 / 16 / 32).
- Padding follows type size (16px label → 8–12px padding; 48px title → ~32px air). Check with an 8px grid overlay.

## Decision load (Hick's law)
- One clear primary action per screen; it must look more important than everything around it.
- Never two buttons that look equally important.
- Hide advanced options until needed; do not show options that are not yet relevant.

## Robustness: test like a real user
Dark mode, largest system font, smallest phone, no network, odd names/inputs (decimal commas such as "350,5"), double-tapping save, denying every permission, 1000× the data you tested with, delete-and-reinstall. Users who hit a failure don't write in. They uninstall.

## Security: what attackers try first
Script in text fields (XSS); changing IDs in URLs (IDOR); guessing `/admin`; API keys in the browser bundle; DB tables readable because row-level security is off; prompt injection ("ignore your instructions") against AI features; making yourself admin at sign-up; brute-forcing login codes (rate-limit them); a reachable `.env`; uploading a "profile picture" that is not an image (sniff the bytes, refuse SVG).

## Legal/cost pitfalls (examples, not legal advice)
Missing privacy policy; API key in frontend (runaway bills); SMS without consent (TCPA); no RLS + breach (CCPA); kids' data without parental consent (COPPA); no rate limit on SMS/2FA (toll fraud); Google Fonts loaded from Google's servers (GDPR, Munich 2022: self-host); no spending limit on hosting (DDoS bills); face scans without consent (BIPA); chatbot inventing policies (company liable).

## Deliberately not adopted
Engagement psychology list (variable reward, FOMO, scarcity, sunk cost, decoy…): know them to recognise dark patterns, but don't build them in. Competitor-teardown tactics: use them only to learn what works.

## iOS projects
Give the agent an Apple-design skill (HIG + WWDC: animations, gestures, transitions) plus a SwiftUI best-practice skill.

## Status in Kontor (2026-12-16)
- Applied: `dvh` for the shell and dialogs; upload bytes sniffed, SVG refused; workspace drag edge scroll, no text selection, Escape cancel and touch from md up (lx-wnk/kontor#577).
- Already true: dark surfaces lift (app < card < raised); `color-mix(in oklch, …)` tokens; no Google Fonts; DOMPurify on rendered markdown; rate limiter on.
- Applied: `--line` / `--line-strong` are alpha (`color-mix(in oklch, slate-400|500 N%, transparent)`), tuned to match the old solid colours on `--card` in both themes, checked with before/after screenshots.
- Applied: font sizes in `rem` (`text-[0.75rem]`, never `text-[12px]`), so they follow the browser font size; hub canvas text stays px.
- Open: the sidebar nav has a 2px gap between items (hover blink, minor).

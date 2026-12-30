// Runs before first paint to prevent a flash of the wrong theme. It lives in a
// file rather than inline because the server sends `script-src 'self'`, which
// blocks an inline script outright — and a blocked theme bootstrap fails
// silently, leaving exactly the flash it exists to prevent.
// Mirrors useTheme.ts + utils/themes.ts (themeId); useTheme.test.ts checks parity.
;(function () {
  const stored = localStorage.getItem('shared-theme') || localStorage.getItem('agent-theme')
  const isDark = stored === 'dark'
    || (stored !== 'light' && !window.matchMedia('(prefers-color-scheme: light)').matches)
  const mode = isDark ? 'dark' : 'light'
  const palette = localStorage.getItem('shared-palette') || localStorage.getItem('agent-palette')
  const known = palette === 'graphite' || palette === 'forest' || palette === 'plum'
  document.documentElement.dataset.theme = known ? `${palette}-${mode}` : mode
  if (isDark)
    document.documentElement.classList.add('dark')
})()

// Runs before first paint to prevent a flash of the wrong theme. It lives in a
// file rather than inline because the server sends `script-src 'self'`, which
// blocks an inline script outright — and a blocked theme bootstrap fails
// silently, leaving exactly the flash it exists to prevent.
// Mirrors useTheme.ts + utils/themes.ts (themeId); useTheme.test.ts checks parity.
;(function () {
  const stored = localStorage.getItem('agent-theme')
  const isDark = stored === 'dark'
    || (stored !== 'light' && !window.matchMedia('(prefers-color-scheme: light)').matches)
  const mode = isDark ? 'dark' : 'light'
  const palette = (!isDark && localStorage.getItem('agent-palette-light')) || localStorage.getItem('agent-palette')
  const known = palette === 'graphite' || palette === 'forest' || palette === 'plum'
  // Any other palette has its tokens stored by useTheme.ts, as they are not in the stylesheet.
  let tokens = null
  try {
    tokens = palette && !known && palette !== 'kontor' && JSON.parse(localStorage.getItem('agent-palette-tokens'))[mode]
  }
  catch {}
  for (const name in tokens || {})
    document.documentElement.style.setProperty(name, tokens[name])
  document.documentElement.dataset.theme = known || tokens ? `${palette}-${mode}` : mode
  if (isDark)
    document.documentElement.classList.add('dark')
})()

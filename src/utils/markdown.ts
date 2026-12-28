import DOMPurify from 'dompurify'
import { Marked } from 'marked'

/**
 * Shared markdown renderer (SSOT for the duplicated component wrappers).
 *
 * Parses markdown with a single `marked` instance, then sanitizes the
 * resulting HTML with DOMPurify before it reaches any `v-html` binding.
 * Dangerous tags/attributes (`<script>`, `onerror`, `javascript:` URLs, …)
 * are stripped, so callers can safely interpolate the output.
 *
 * Component-specific pre-processing (e.g. RefinementChat's `cleanContent`)
 * must run BEFORE calling this function — keep it local to the component.
 */
const md = new Marked({ breaks: true, gfm: true })

// An instance of its own, so the hook stays with rendered markdown.
const purify = DOMPurify(window)
const OUTSIDE_RE = /^(?:https?|mailto):/i
// Without a target a link would replace Kontor, and the app has no way back.
purify.addHook('afterSanitizeAttributes', (node) => {
  if (node.tagName === 'A' && OUTSIDE_RE.test(node.getAttribute('href') ?? '')) {
    node.setAttribute('target', '_blank')
    node.setAttribute('rel', 'noopener noreferrer')
  }
})

export function renderMarkdown(text: string): string {
  return purify.sanitize(md.parse(text, { async: false }) as string)
}

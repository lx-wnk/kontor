import type { MarkedExtension, Tokens } from 'marked'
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

// Claude's output styles draw rules in backticks (`★ Insight ─────`, `─────`), and an indented line of
// dashes is Markdown code too. None of them is code: a bare rule is a rule, a titled one its title.
const RULE_RE = /^(`*)(?:[─━═]{3,}|[-_=*]{3,})\1$/
const isRule = (line: string) => RULE_RE.test(line.replace(/[ \t]/g, ''))
const RULE_END_RE = /[─━═]{3}$/
const RULE_EDGES_RE = /^[─━═ ]+|[─━═ ]+$/g

const rules: MarkedExtension = {
  extensions: [{
    name: 'rule',
    level: 'block',
    // Where the paragraph before a rule has to end.
    start(src) {
      let at = src.indexOf('\n')
      while (at !== -1) {
        const next = src.indexOf('\n', at + 1)
        const line = src.slice(at + 1, next === -1 ? undefined : next)
        if (isRule(line))
          return at
        // A blank line ends the paragraph anyway; reading on would make long notes slow.
        if (!line.trim())
          return
        at = next
      }
    },
    tokenizer(src) {
      const raw = src.slice(0, src.indexOf('\n') + 1 || undefined)
      return isRule(raw.trim()) ? { type: 'hr', raw } : undefined
    },
  }],
  walkTokens(token) {
    if (token.type !== 'codespan' || !RULE_END_RE.test(token.text))
      return
    const title = token.text.replace(RULE_EDGES_RE, '')
    if (title)
      Object.assign(token, { type: 'strong', tokens: [{ type: 'text', raw: title, text: title }] })
  },
}
md.use(rules)

const escapeHtml = (text: string) => text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')

// A tag in a description or a plan is text someone wrote, such as `List<string>`, so it stays visible.
const plain = new Marked({ breaks: true, gfm: true }, rules, { renderer: { html: ({ text }) => escapeHtml(text) } })

const preview = new Marked({ gfm: true }, rules, {
  renderer: {
    html: ({ text }) => escapeHtml(text),
    code: ({ text }) => `<code>${escapeHtml(text)}</code> `,
    heading({ tokens }) { return `<strong>${this.parser.parseInline(tokens)}</strong> ` },
    paragraph({ tokens }) { return `${this.parser.parseInline(tokens)} ` },
    blockquote({ tokens }) { return this.parser.parse(tokens) },
    list({ items, ordered, start }) { return items.map((item, i) => `${ordered ? `${Number(start) + i}.` : '•'} ${this.parser.parse(item.tokens)} `).join('') },
    checkbox: ({ checked }) => checked ? '☑ ' : '☐ ',
    table({ rows }) {
      const cells = (row: Tokens.TableCell[]) => row.map(c => this.parser.parseInline(c.tokens)).filter(Boolean).join(': ')
      return `${rows.map(cells).filter(Boolean).join(' · ')} `
    },
    hr: () => '',
    br: () => ' ',
    link({ tokens }) { return this.parser.parseInline(tokens) },
    image: ({ text }) => escapeHtml(text),
  },
})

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

/** Like renderMarkdown, for text that is no HTML: tags in it are shown, not applied. */
export function renderPlainMarkdown(text: string): string {
  return purify.sanitize(plain.parse(text, { async: false }))
}

/** One run of text for a row or a clamped line: emphasis and code stay, blocks are joined, links lose their target. */
export function renderMarkdownPreview(text: string): string {
  const html = preview.parse(text, { async: false })
  return purify.sanitize(html, { ALLOWED_TAGS: ['strong', 'em', 'del', 'code'], ALLOWED_ATTR: [] }).trim()
}

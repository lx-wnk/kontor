import { sanitizeHtml } from '@/composables/useSafeHtml'

const TAGS = ['p', 'div', 'br', 'hr', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'ul', 'ol', 'li', 'blockquote', 'pre', 'code', 'b', 'strong', 'i', 'em', 'u', 's', 'table', 'thead', 'tbody', 'tr', 'td', 'th']

/**
 * A mail's HTML for the person who decides whether it is sent: every text in it,
 * also what its styles would hide, with the address of each link and image
 * written out. Nothing is loaded and nothing can be clicked.
 */
export function readableMailHtml(html: string): string {
  // Parsed in a document of its own, which neither runs nor loads anything.
  const doc = new DOMParser().parseFromString(html, 'text/html')
  for (const link of doc.querySelectorAll('a[href], area[href]')) {
    const href = link.getAttribute('href')!
    if (link.textContent?.trim() !== href)
      link.append(` (${href})`)
  }
  for (const image of doc.querySelectorAll('img'))
    image.replaceWith(`[Image: ${[image.alt, image.getAttribute('src')].filter(Boolean).join(', ')}]`)
  return sanitizeHtml(doc.body.innerHTML, { ALLOWED_TAGS: TAGS, ALLOWED_ATTR: [] })
}

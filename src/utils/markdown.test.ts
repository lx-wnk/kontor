import { describe, expect, it } from 'vitest'
import { renderMarkdown, renderMarkdownPreview, renderPlainMarkdown } from './markdown'

describe('renderMarkdown', () => {
  describe('legitimate markdown rendering', () => {
    it('renders bold text', () => {
      expect(renderMarkdown('**bold**')).toContain('<strong>bold</strong>')
    })

    it('renders headings', () => {
      expect(renderMarkdown('# Title')).toMatch(/<h1[^>]*>Title<\/h1>/)
    })

    it('renders unordered lists', () => {
      const html = renderMarkdown('- one\n- two')
      expect(html).toContain('<ul>')
      expect(html).toContain('<li>one</li>')
      expect(html).toContain('<li>two</li>')
    })

    it('renders inline code', () => {
      expect(renderMarkdown('`code`')).toContain('<code>code</code>')
    })

    it('renders fenced code blocks (gfm)', () => {
      const html = renderMarkdown('```\nconst x = 1\n```')
      expect(html).toContain('<pre>')
      expect(html).toContain('<code>')
    })

    it('draws a line of dashes as a rule, never as code', () => {
      const insight = renderMarkdown('`★ Insight ─────────────`\nText\n`─────────────────────`\nMore')
      expect(insight).not.toContain('<code>')
      expect(insight).toContain('<strong>★ Insight</strong>')
      expect(insight).toMatch(/Text<\/p>\s*<hr>\s*<p>More/)
      expect(renderMarkdown('- a\n- b\n`─────────────`')).not.toContain('<code>')
      expect(renderMarkdown('Text\n\n    ----------\n\nMore')).toBe('<p>Text</p>\n<hr>\n<p>More</p>\n')
      expect(renderMarkdown('One\n─────────\nTwo')).toBe('<p>One</p>\n<hr>\n<p>Two</p>\n')
    })

    it('keeps headings, fenced code and tables that contain dashes', () => {
      expect(renderMarkdown('Title\n---')).toMatch(/<h2[^>]*>Title<\/h2>/)
      expect(renderMarkdown('```\n-----\n```')).toContain('<pre><code>-----')
      expect(renderMarkdown('`a ---`')).toContain('<code>a ---</code>')
      expect(renderMarkdown('| a | b |\n|---|---|\n| 1 | 2 |')).toContain('<table>')
      expect(renderMarkdown('`<b> ─────`')).toContain('<strong>&lt;b&gt;</strong>')
    })

    it('converts single newlines to <br> (breaks: true)', () => {
      expect(renderMarkdown('line one\nline two')).toContain('<br>')
    })

    it('renders safe links and keeps the href', () => {
      const html = renderMarkdown('[Example](https://example.com)')
      expect(html).toContain('href="https://example.com"')
      expect(html).toContain('>Example</a>')
    })
  })

  describe('xSS payload neutralization', () => {
    it('strips <script> tags', () => {
      const html = renderMarkdown('<script>alert(1)</script>')
      expect(html).not.toContain('<script')
      expect(html.toLowerCase()).not.toContain('alert(1)')
    })

    it('strips onerror handlers from <img>', () => {
      const html = renderMarkdown('<img src=x onerror=alert(1)>')
      expect(html).not.toContain('onerror')
      expect(html.toLowerCase()).not.toContain('alert(1)')
    })

    it('strips onclick handlers from <a>', () => {
      const html = renderMarkdown('<a href="#" onclick="alert(1)">click</a>')
      expect(html).not.toContain('onclick')
      expect(html.toLowerCase()).not.toContain('alert(1)')
    })

    it('strips javascript: URLs from markdown links', () => {
      const html = renderMarkdown('[click](javascript:alert(1))')
      expect(html.toLowerCase()).not.toContain('javascript:')
    })

    it('strips javascript: URLs from raw anchor tags', () => {
      const html = renderMarkdown('<a href="javascript:alert(1)">x</a>')
      expect(html.toLowerCase()).not.toContain('javascript:')
    })

    it('strips inline event handlers from arbitrary elements', () => {
      const html = renderMarkdown('<div onmouseover="alert(1)">hover</div>')
      expect(html).not.toContain('onmouseover')
      expect(html.toLowerCase()).not.toContain('alert(1)')
    })

    it('strips <iframe> tags', () => {
      const html = renderMarkdown('<iframe src="https://evil.example"></iframe>')
      expect(html).not.toContain('<iframe')
    })
  })

  it('ends a paragraph at a rule and looks for one no further than the paragraph', () => {
    expect(renderMarkdown('text\n`─────`\nmore')).toMatch(/<p>text<\/p>\s*<hr>\s*<p>more<\/p>/)
    expect(renderMarkdown('one\n\ntwo\n─────')).toMatch(/<p>one<\/p>\s*<p>two<\/p>\s*<hr>/)
  })

  it('opens links to other sites outside Kontor', () => {
    expect(renderMarkdown('[a](https://example.com)')).toContain('target="_blank" rel="noopener noreferrer"')
    expect(renderMarkdown('[a](#heading)')).not.toContain('target=')
  })

  it('returns an empty string for empty input', () => {
    expect(renderMarkdown('').trim()).toBe('')
  })
})

describe('renderPlainMarkdown', () => {
  it('formats the text and keeps a tag in it visible', () => {
    const html = renderPlainMarkdown('**Use** List<string>\n\n<script>alert(1)</script>')
    expect(html).toContain('<strong>Use</strong> List&lt;string&gt;')
    expect(html).toContain('&lt;script&gt;')
  })
})

describe('renderMarkdownPreview', () => {
  it('joins blocks into one run of formatted text', () => {
    expect(renderMarkdownPreview('# Done\n\n`calendar` is **green**.\n\n| | Value |\n|---|---|\n| Commit | `abc` |\n| Exit | 0 |\n\n- one\n- two\n\n```\n{"a":1}\n```'))
      .toBe('<strong>Done</strong> <code>calendar</code> is <strong>green</strong>. Commit: <code>abc</code> · Exit: 0 • one • two <code>{"a":1}</code>')
  })

  it('keeps the numbers of a list', () => {
    expect(renderMarkdownPreview('3. one\n4. two')).toBe('3. one 4. two')
  })

  it('leaves no link, image or tag that would act inside a button', () => {
    expect(renderMarkdownPreview('[PR 1](https://example.com) ![shot](https://example.com/a.png) <img src=x onerror=alert(1)>'))
      .toBe('PR 1 shot &lt;img src=x onerror=alert(1)&gt;')
  })
})

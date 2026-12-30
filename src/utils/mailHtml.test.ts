import { describe, expect, it } from 'vitest'
import { readableMailHtml } from './mailHtml'

describe('readableMailHtml', () => {
  it('shows what the styles hide and writes out where links and images point', () => {
    const out = readableMailHtml('<style>.x{display:none}</style><p class="x" style="display:none">secret</p><a href="https://evil.example/x">https://bank.example</a><img src="https://track.example/1.gif" alt="Logo">')
    expect(out).toBe('<p>secret</p>https://bank.example (https://evil.example/x)[Image: Logo, https://track.example/1.gif]')
  })

  it('leaves nothing that runs, loads or can be clicked', () => {
    const out = readableMailHtml('<script>x()</script><p onclick="x()">Hi</p><iframe src="https://a.example"></iframe><svg onload="x()"></svg><a href="javascript:x()">go</a>')
    expect(out).toBe('<p>Hi</p>go (javascript:x())')
  })
})

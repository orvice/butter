import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import { Markdown } from './markdown'
import { imageAddress } from './remote-image'

describe('imageAddress', () => {
  const address = (src?: string) =>
    imageAddress(src, 'https://butter.example.com/chat?thread=t')
  it('begins with the host that would be asked', () => {
    expect(address('https://evil.test/x.png?d=secret')).toBe(
      'evil.test/x.png?d=secret'
    )
    expect(address('HtTp://EVIL.test/x')).toBe('evil.test/x')
    expect(address('//evil.test/x')).toBe('evil.test/x')
    expect(address('/api/x')).toBe('butter.example.com/api/x')
  })
  it('does not take what comes before an @ for the host', () => {
    expect(address('https://butter.example.com@evil.test/x')).toBe(
      'evil.test/x'
    )
  })
  it('shows a name that only looks like another one', () => {
    expect(address('https://exаmple.com/x')).toMatch(/^xn--/)
  })
  it('is nothing for other schemes', () => {
    for (const src of [
      undefined,
      '',
      'data:image/png;base64,AAAA',
      'javascript:alert(1)',
      'blob:https://butter.example.com/1',
      'mailto:a@evil.test',
      'https://',
    ])
      expect(address(src)).toBeNull()
  })
})

describe('an image in a message', () => {
  const sources: Record<string, string> = {
    plain: '![chart](https://evil.test/x?d=1)',
    'with a mixed-case scheme': '![chart](HTTPS://evil.test/x)',
    'without a scheme': '![chart](//evil.test/x)',
    relative: '![chart](/api/x)',
    'by reference': '![chart][1]\n\n[1]: https://evil.test/x',
    'with a title': '![chart](https://evil.test/x "t")',
    'as data': '![chart](data:image/png;base64,AAAA)',
    'in a table': '| a |\n| - |\n| ![chart](https://evil.test/x) |',
    'in a link': '[![chart](https://evil.test/x)](https://evil.test/y)',
    'as HTML': '<img src="https://evil.test/x" alt="chart">',
    'in a footnote': 'x[^1]\n\n[^1]: ![chart](https://evil.test/x)',
  }
  for (const [name, text] of Object.entries(sources))
    for (const keepLines of [false, true])
      it(`${name} is no <img> (${keepLines ? 'user' : 'reply'})`, () => {
        const html = renderToStaticMarkup(
          createElement(Markdown, { text, keepLines })
        )
        expect(html).not.toMatch(/<(img|picture|source|link|iframe)\b/i)
        expect(html).not.toMatch(/url\(|srcset/i)
        expect(html).toContain('chart')
      })
  it('offers to load where there is something to load', () => {
    const offers = (text: string) =>
      renderToStaticMarkup(createElement(Markdown, { text })).includes(
        'Load image'
      )
    expect(offers(sources.plain)).toBe(true)
    expect(offers(sources['as data'])).toBe(false)
    // A button in a link would open the link, too.
    expect(offers(sources['in a link'])).toBe(false)
  })
})

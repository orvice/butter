const DROPPED = new Set([
  'script',
  'style',
  'template',
  'iframe',
  'object',
  'svg',
  'noscript',
  'title',
])
const BLOCKS = new Set([
  'address',
  'article',
  'blockquote',
  'div',
  'h1',
  'h2',
  'h3',
  'h4',
  'h5',
  'h6',
  'hr',
  'ol',
  'p',
  'pre',
  'section',
  'table',
  'tr',
  'ul',
])

/**
 * The text of HTML that other people wrote, with its paragraphs, list items,
 * and where links lead. The HTML is read in a document of its own, where no
 * script runs and nothing loads.
 */
export function htmlText(html: string) {
  const body = new DOMParser().parseFromString(html, 'text/html').body
  return textOf(body)
    .replace(/[ \t]+\n/g, '\n')
    .replace(/\n{3,}/g, '\n\n')
    .trim()
}

function textOf(parent: Node, pre = false): string {
  return Array.from(parent.childNodes, (node) => {
    if (node.nodeType === Node.TEXT_NODE) {
      const text = node.textContent ?? ''
      return pre ? text : text.replace(/\s+/g, ' ')
    }
    if (!(node instanceof Element)) return ''
    const tag = node.nodeName.toLowerCase()
    if (DROPPED.has(tag)) return ''
    if (tag === 'br') return '\n'
    if (tag === 'img') {
      const alt = node.getAttribute('alt')
      return `[Image${alt ? `: ${alt}` : ''}]`
    }
    if (tag === 'input')
      return node.getAttribute('type') === 'checkbox'
        ? node.hasAttribute('checked')
          ? '[x] '
          : '[ ] '
        : ''
    const text = textOf(node, pre || tag === 'pre')
    if (tag === 'li') return `\n- ${text.trim().replace(/\]\s+/, '] ')}`
    if (tag === 'td' || tag === 'th') return `${text.trim()} | `
    if (tag === 'a') {
      const href = node.getAttribute('href') ?? ''
      return /^https?:/i.test(href) && href !== text.trim()
        ? `${text} (${href})`
        : text
    }
    return BLOCKS.has(tag) ? `\n\n${text}\n\n` : text
  }).join('')
}

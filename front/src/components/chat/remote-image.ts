// imageAddress is where an image in a message would be fetched from: its
// address without the scheme, the host first. It is null for what is no web
// address, and nothing is offered to load then. base is the page's address,
// which a relative address starts from.
export function imageAddress(
  src: string | undefined,
  base: string
): string | null {
  if (!src || !URL.canParse(src, base)) return null
  const url = new URL(src, base)
  if (url.protocol !== 'https:' && url.protocol !== 'http:') return null
  return url.host + url.pathname + url.search
}

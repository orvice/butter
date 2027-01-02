/** https, or http for this machine: what the server accepts as an address. */
export function isPublicUrl(value: string): boolean {
  if (!URL.canParse(value)) return false
  const { protocol, hostname } = new URL(value)
  return (
    protocol === 'https:' ||
    (protocol === 'http:' && /^(localhost|127\..*|\[::1\])$/.test(hostname))
  )
}

/** The same without anything after the host. */
export function isPublicOrigin(value: string): boolean {
  return isPublicUrl(value) && /^https?:\/\/[^/?#@]+\/?$/i.test(value)
}

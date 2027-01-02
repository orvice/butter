import { useState, type MouseEvent } from 'react'
import { ImageOff } from 'lucide-react'
import { imageAddress } from './remote-image'

// MessageImage is an image in the Markdown of a message. It never loads by
// itself: a model that has read text from outside can be talked into putting
// what it knows into the address of an image, and the browser would send that
// without a click. So it shows what it is and the address it would ask, and
// loads when the reader says so. The mobile app shows the text alone.
export function MessageImage({ src, alt }: { src?: string; alt?: string }) {
  // The address the reader agreed to, not just that they did: while a reply
  // streams in, the address can still grow.
  const [agreed, setAgreed] = useState('')
  const [failed, setFailed] = useState('')
  const address = imageAddress(src, globalThis.location?.href ?? 'http://x')
  if (!src || address === null) return <ImageText alt={alt} />
  if (agreed === src) {
    return (
      <img
        src={src}
        alt={alt ?? ''}
        referrerPolicy='no-referrer'
        onError={() => {
          setAgreed('')
          setFailed(src)
        }}
        className='my-2 max-h-96 max-w-full rounded-md'
      />
    )
  }
  const load = (event: MouseEvent) => {
    event.preventDefault()
    setAgreed(src)
  }
  return (
    <span className='my-1 inline-flex max-w-full items-center gap-2 rounded-md border border-border/70 bg-muted/35 py-1 ps-2.5 pe-1 align-middle text-xs'>
      <ImageOff aria-hidden className='size-3.5 shrink-0 opacity-70' />
      <span className='min-w-0'>
        <span className='block truncate font-medium'>
          {alt || 'Image'}
          {failed === src && (
            <span className='font-normal'> (could not be loaded)</span>
          )}
        </span>
        <span
          className='line-clamp-3 break-all text-muted-foreground'
          title={src}
          dir='ltr'
        >
          {address}
        </span>
      </span>
      <button
        type='button'
        onClick={load}
        className='shrink-0 rounded px-2 py-1 font-medium transition-colors hover:bg-muted focus-visible:outline-2 focus-visible:outline-ring'
      >
        Load image
      </button>
    </span>
  )
}

// ImageText stands for an image that cannot load, or is part of a link, where
// a button has no place.
export function ImageText({ alt }: { alt?: string }) {
  return <span>[{alt ? `Image: ${alt}` : 'Image'}]</span>
}

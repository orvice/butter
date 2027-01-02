import { ChevronLeft, ChevronRight } from 'lucide-react'
import { Button } from '@/components/ui/button'

interface TokenPagerProps {
  /** Names the navigation, such as "Pages of the log". */
  label: string
  /** The tokens of the pages up to the one that is shown. The first is ''. */
  tokens: string[]
  /** The token of the next page, if there is one. */
  nextToken: string | undefined
  onChange: (tokens: string[]) => void
}

/** Goes back and forth in a list that the server returns in pages. */
export function TokenPager({
  label,
  tokens,
  nextToken,
  onChange,
}: TokenPagerProps) {
  if (tokens.length === 1 && !nextToken) return null
  return (
    <nav
      aria-label={label}
      className='mt-3 flex items-center justify-end gap-2 text-xs text-muted-foreground'
    >
      <Button
        type='button'
        size='icon'
        variant='outline'
        aria-label='Previous page'
        disabled={tokens.length === 1}
        onClick={() => onChange(tokens.slice(0, -1))}
      >
        <ChevronLeft />
      </Button>
      <span aria-live='polite'>Page {tokens.length}</span>
      <Button
        type='button'
        size='icon'
        variant='outline'
        aria-label='Next page'
        disabled={!nextToken}
        onClick={() => nextToken && onChange([...tokens, nextToken])}
      >
        <ChevronRight />
      </Button>
    </nav>
  )
}

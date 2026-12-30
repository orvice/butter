import { useEffect, useState } from 'react'
import { Check, Copy } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

/** A read-only value to paste somewhere else, with a copy button. */
export function CopyField({
  id,
  label,
  value,
  emptyHint,
}: {
  id: string
  label: string
  value: string
  emptyHint?: string
}) {
  // Counts the copies while the last one is being confirmed.
  const [copies, setCopies] = useState(0)
  useEffect(() => {
    if (!copies) return
    const timer = setTimeout(() => setCopies(0), 1500)
    return () => clearTimeout(timer)
  }, [copies])

  return (
    <div className='space-y-1'>
      <label htmlFor={id} className='text-sm font-medium'>
        {label}
      </label>
      <div className='flex gap-2'>
        <Input
          id={id}
          readOnly
          value={value}
          placeholder={emptyHint}
          className='font-mono text-xs'
        />
        <Button
          type='button'
          variant='outline'
          size='icon'
          aria-label={`Copy ${label}`}
          disabled={!value}
          onClick={async () => {
            try {
              await navigator.clipboard.writeText(value)
              setCopies((n) => n + 1)
            } catch {
              toast.error('Could not copy to the clipboard')
            }
          }}
        >
          {copies ? (
            <Check className='h-4 w-4' />
          ) : (
            <Copy className='h-4 w-4' />
          )}
        </Button>
        <span role='status' className='sr-only'>
          {copies ? `${label} copied` : ''}
        </span>
      </div>
    </div>
  )
}

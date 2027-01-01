import { useEffect, useId, useState } from 'react'
import { Check, Copy } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'

/**
 * Text to paste somewhere else, over several lines if need be. It is not an
 * input, because a browser can keep the content of inputs with its history.
 */
export function CopyBlock({ label, value }: { label: string; value: string }) {
  const labelId = useId()
  // Counts the copies while the last one is being confirmed.
  const [copies, setCopies] = useState(0)
  useEffect(() => {
    if (!copies) return
    const timer = setTimeout(() => setCopies(0), 1500)
    return () => clearTimeout(timer)
  }, [copies])

  return (
    <div role='group' aria-labelledby={labelId} className='space-y-1'>
      <div id={labelId} className='text-sm font-medium'>
        {label}
      </div>
      <div className='flex items-start gap-2'>
        <pre className='min-w-0 flex-1 rounded-md border bg-muted p-3 font-mono text-xs wrap-anywhere whitespace-pre-wrap'>
          {value}
        </pre>
        <Button
          type='button'
          variant='outline'
          size='icon'
          aria-label={`Copy ${label}`}
          onClick={async () => {
            try {
              await navigator.clipboard.writeText(value)
              setCopies((n) => n + 1)
            } catch {
              toast.error('Could not copy to the clipboard')
            }
          }}
        >
          {copies ? <Check /> : <Copy />}
        </Button>
        <span role='status' className='sr-only'>
          {copies ? `${label} copied` : ''}
        </span>
      </div>
    </div>
  )
}

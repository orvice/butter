import { WifiOff } from 'lucide-react'
import { useOnlineStatus } from '@/hooks/use-online-status'

/** Persistent notice while the browser reports no network connection. */
export function OfflineBanner() {
  const online = useOnlineStatus()
  if (online) return null

  return (
    <div
      role='status'
      aria-live='polite'
      className='fixed inset-x-0 top-0 z-[100] flex items-center justify-center gap-2 bg-destructive px-4 py-1.5 text-sm text-white'
    >
      <WifiOff className='size-4 shrink-0' aria-hidden='true' />
      <span>You are offline. Sign-in, chat and data need a connection.</span>
    </div>
  )
}

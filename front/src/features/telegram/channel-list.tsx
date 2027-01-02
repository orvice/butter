import { Link } from '@tanstack/react-router'
import type { TelegramChannel } from '@/gen/agents/v1/telegram_pb'
import { ListTree, Plus } from 'lucide-react'
import { useTelegramChannels } from '@/api/telegram'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { StatusBadge } from '@/components/butter/primitives'
import { DataTable, type Column } from '@/components/data-table'
import { Button } from '@/components/ui/button'
import { RECEIVE_MODE_LABELS } from './labels'
import { CredentialStateBadge } from './shared'

const COLUMNS: Column<TelegramChannel>[] = [
  {
    header: 'Bot',
    cell: (channel) => (
      <div>
        <Link
          to='/telegram-channels/$id'
          params={{ id: channel.id }}
          className='font-medium underline-offset-4 hover:underline'
        >
          {channel.name || channel.key}
        </Link>
        <p className='font-mono text-xs text-muted-foreground'>
          {channel.botUsername ? `@${channel.botUsername}` : 'unknown bot'} · id{' '}
          {channel.botId}
        </p>
      </div>
    ),
  },
  {
    header: 'Direction',
    cell: (channel) =>
      [
        channel.inboundEnabled && 'Inbound',
        channel.outboundEnabled && 'Outbound',
      ]
        .filter(Boolean)
        .join(', ') || <StatusBadge status='disabled' />,
  },
  {
    header: 'Receives by',
    cell: (channel) => RECEIVE_MODE_LABELS[channel.receiveMode] ?? 'Unset',
  },
  {
    header: 'Bot token',
    cell: (channel) => <CredentialStateBadge state={channel.credentialState} />,
  },
  {
    header: '',
    cell: (channel) => (
      <div className='flex lg:justify-end'>
        <Button variant='secondary' size='sm' asChild>
          <Link to='/telegram-channels/$id' params={{ id: channel.id }}>
            Manage
          </Link>
        </Button>
      </div>
    ),
  },
]

export function TelegramChannelList() {
  const { data: channels, isLoading } = useTelegramChannels()

  return (
    <Page>
      <PageHeader
        title='Telegram Channels'
        subtitle='Each channel is one Telegram bot transport. Addresses live in its destinations.'
        actions={
          <div className='flex gap-2'>
            <Button variant='outline' asChild>
              <Link to='/telegram-updates'>
                <ListTree className='h-4 w-4' />
                Updates
              </Link>
            </Button>
            <Button asChild>
              <Link to='/telegram-channels/create'>
                <Plus className='h-4 w-4' />
                Add bot
              </Link>
            </Button>
          </div>
        }
      />
      <PageScroll>
        <DataTable
          columns={COLUMNS}
          data={channels}
          isLoading={isLoading}
          emptyMessage='No Telegram channels yet'
          emptyDescription='Add a bot token to register one.'
        />
      </PageScroll>
    </Page>
  )
}

import { useState } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import {
  BarkCredentialState,
  type BarkDestination,
} from '@/gen/agents/v1/bark_pb'
import {
  BellRing,
  KeyRound,
  MoreVertical,
  Pencil,
  Plus,
  Send,
  Trash2,
} from 'lucide-react'
import { toast } from 'sonner'
import {
  useBarkDestinations,
  useDeleteBarkDestination,
  useSendBarkTestMessage,
  useUpdateBarkDestination,
} from '@/api/bark-destinations'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Switch } from '@/components/ui/switch'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { DataTable, type Column } from '@/components/data-table'
import { DeleteDialog } from '@/components/delete-dialog'

export function BarkDestinationList() {
  const { data, isLoading } = useBarkDestinations()
  const deleteMutation = useDeleteBarkDestination()
  const updateMutation = useUpdateBarkDestination()
  const testPush = useSendBarkTestMessage()
  const navigate = useNavigate()
  const [deleteTarget, setDeleteTarget] = useState<string | null>(null)

  function toggle(row: BarkDestination, outboundEnabled: boolean) {
    updateMutation.mutate(
      {
        id: row.id,
        key: row.key,
        name: row.name,
        serverUrl: row.serverUrl,
        outboundEnabled,
        group: row.group,
        level: row.level,
        sound: row.sound,
        icon: row.icon,
        url: row.url,
      },
      {
        onSuccess: () =>
          toast.success(
            outboundEnabled ? 'Outbound enabled' : 'Outbound disabled'
          ),
        onError: (err) => toast.error(err.message),
      }
    )
  }

  const columns: Column<BarkDestination>[] = [
    {
      header: 'Destination',
      cell: (row) => (
        <div className='flex items-center gap-2'>
          <BellRing className='h-4 w-4 text-muted-foreground' />
          <div>
            <div className='font-medium'>{row.name || row.key}</div>
            <div className='line-clamp-1 max-w-md text-xs text-muted-foreground'>
              {row.key} · {row.serverUrl || 'https://api.day.app'}
            </div>
          </div>
        </div>
      ),
    },
    {
      header: 'Outbound',
      cell: (row) => (
        <Switch
          aria-label={`Outbound enabled for ${row.key}`}
          checked={row.outboundEnabled}
          disabled={updateMutation.isPending}
          onCheckedChange={(v) => toggle(row, v)}
        />
      ),
    },
    {
      header: 'Device key',
      cell: (row) =>
        row.credentialState === BarkCredentialState.SET ? (
          <KeyRound className='h-4 w-4 text-success' />
        ) : (
          <Badge variant='outline' className='text-muted-foreground'>
            Missing
          </Badge>
        ),
    },
    {
      header: '',
      cell: (row) => (
        <div className='flex justify-end'>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant='ghost' size='icon'>
                <MoreVertical className='h-4 w-4' />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align='end'>
              <DropdownMenuItem
                onClick={() =>
                  navigate({
                    to: '/bark-destinations/$id',
                    params: { id: row.id },
                  })
                }
              >
                <Pencil className='mr-2 h-4 w-4' /> Edit
              </DropdownMenuItem>
              <DropdownMenuItem
                disabled={testPush.isPending}
                onClick={() =>
                  testPush.mutate(
                    { id: row.id },
                    {
                      onSuccess: () => toast.success('Test push sent'),
                      onError: (err) => toast.error(err.message),
                    }
                  )
                }
              >
                <Send className='mr-2 h-4 w-4' /> Send test push
              </DropdownMenuItem>
              <DropdownMenuItem
                className='text-destructive'
                onClick={() => setDeleteTarget(row.id)}
              >
                <Trash2 className='mr-2 h-4 w-4' /> Delete
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      ),
    },
  ]

  return (
    <Page>
      <PageHeader
        title='Bark Destinations'
        subtitle='Bark devices that Notify Groups deliver to. Device keys are stored encrypted.'
        actions={
          <Button size='sm' asChild>
            <Link to='/bark-destinations/create'>
              <Plus className='size-4' />
              Add Destination
            </Link>
          </Button>
        }
      />
      <PageScroll>
        <DataTable
          columns={columns}
          data={data}
          isLoading={isLoading}
          emptyMessage='No Bark Destinations yet.'
        />
      </PageScroll>

      <DeleteDialog
        open={!!deleteTarget}
        onOpenChange={(open) => !open && setDeleteTarget(null)}
        title='Delete Bark Destination'
        description='Delete this Bark Destination? Destinations still used by a Notify Group cannot be deleted.'
        loading={deleteMutation.isPending}
        onConfirm={() => {
          if (deleteTarget) {
            deleteMutation.mutate(deleteTarget, {
              onSuccess: () => {
                toast.success('Bark Destination deleted')
                setDeleteTarget(null)
              },
              onError: (err) => {
                toast.error(err.message)
                setDeleteTarget(null)
              },
            })
          }
        }}
      />
    </Page>
  )
}

import { useState } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import type { ModelGroup } from '@/types/api'
import { Layers, MoreHorizontal, Pencil, Plus, Trash2 } from 'lucide-react'
import { toast } from 'sonner'
import {
  connectErrorMessage,
  useDeleteModelGroup,
  useModelGroups,
} from '@/api/model-groups'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { DataTable, type Column } from '@/components/data-table'
import { DeleteDialog } from '@/components/delete-dialog'
import { DEFAULT_FIRST_OUTPUT_TIMEOUT_SECONDS, groupRef } from './members'

function timeoutLabel(group: ModelGroup): string {
  const seconds = group.first_output_timeout_seconds
  if (!seconds) {
    return `Default (${DEFAULT_FIRST_OUTPUT_TIMEOUT_SECONDS}s)`
  }
  return `${seconds}s`
}

export function ModelGroupList() {
  const { data, isLoading } = useModelGroups()
  const deleteMutation = useDeleteModelGroup()
  const navigate = useNavigate()
  const [deleteTarget, setDeleteTarget] = useState<ModelGroup | null>(null)

  const groups = data?.model_groups ?? []

  const columns: Column<ModelGroup>[] = [
    {
      header: 'Group',
      cell: (row) => (
        <div className='flex items-center gap-2'>
          <Layers className='h-4 w-4 text-muted-foreground' />
          <div>
            <div className='font-medium'>{row.name}</div>
            <div className='font-mono text-xs text-muted-foreground'>
              {row.group_id ? groupRef(row.group_id) : '—'}
            </div>
          </div>
        </div>
      ),
    },
    {
      header: 'Members',
      cell: (row) => (
        <div className='flex flex-wrap gap-1'>
          {(row.members ?? []).slice(0, 4).map((member) => (
            <Badge
              key={`${member.provider}:${member.model}`}
              variant='secondary'
              className='font-mono text-[10px]'
            >
              {member.provider}/{member.model}
            </Badge>
          ))}
          {(row.members?.length ?? 0) > 4 ? (
            <Badge variant='outline' className='text-[10px]'>
              +{(row.members?.length ?? 0) - 4}
            </Badge>
          ) : null}
          {(row.members?.length ?? 0) === 0 ? (
            <span className='text-sm text-muted-foreground'>-</span>
          ) : null}
        </div>
      ),
    },
    {
      header: 'Timeout',
      cell: (row) => (
        <span className='text-sm text-muted-foreground'>
          {timeoutLabel(row)}
        </span>
      ),
    },
    {
      header: '',
      cell: (row) => (
        <div className='flex justify-end'>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant='ghost' size='icon'>
                <MoreHorizontal className='h-4 w-4' />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align='end'>
              <DropdownMenuItem
                onClick={() =>
                  navigate({
                    to: '/model-groups/$groupId/edit',
                    params: { groupId: row.group_id },
                  })
                }
              >
                <Pencil className='mr-2 h-4 w-4' /> Edit
              </DropdownMenuItem>
              <DropdownMenuItem
                className='text-destructive'
                onClick={() => setDeleteTarget(row)}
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
        title='Model Groups'
        subtitle='Ordered failover across workspace model providers.'
        actions={
          <Button size='sm' asChild>
            <Link to='/model-groups/create'>
              <Plus className='size-4' />
              Add Group
            </Link>
          </Button>
        }
      />
      <PageScroll>
        <DataTable
          columns={columns}
          data={groups}
          isLoading={isLoading}
          emptyMessage='No model groups configured. Create one to rotate across providers.'
        />
      </PageScroll>

      <DeleteDialog
        open={!!deleteTarget}
        onOpenChange={(open) => !open && setDeleteTarget(null)}
        title='Delete Model Group'
        description='Are you sure you want to delete this model group? Agents or channels referencing group:<id> will stop resolving it.'
        loading={deleteMutation.isPending}
        onConfirm={() => {
          if (deleteTarget) {
            deleteMutation.mutate(deleteTarget.group_id, {
              onSuccess: () => {
                toast.success('Model group deleted')
                setDeleteTarget(null)
              },
              onError: (err) => toast.error(connectErrorMessage(err)),
            })
          }
        }}
      />
    </Page>
  )
}

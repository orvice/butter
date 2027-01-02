import { useState } from 'react'
import { useInfiniteQuery } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { personId, personName } from './labels'
import { Note } from './parts'
import { UNCACHED, useDebounced, type Station } from './use-station'

/**
 * The values of one dimension to choose from, read while the list is open.
 *
 * They come exclusively from the workspace's visible local projection.
 * Searching or paging them never calls a provider discovery API.
 */
export function useFacet(
  { client, prefix }: Station,
  dimension: 'project' | 'assignee',
  context: {
    kind: string
    connectionId?: string
    scopeId?: string
    provider?: string
    sourceId?: string
  }
) {
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const needle = useDebounced(search.trim())
  const facets = useInfiniteQuery({
    ...UNCACHED,
    queryKey: [...prefix, 'facets', dimension, context, needle],
    initialPageParam: '',
    queryFn: ({ signal, pageParam }) =>
      client.listFilterOptions(
        {
          ...context,
          dimension,
          search: needle,
          pageSize: 50,
          pageToken: pageParam,
        },
        { signal }
      ),
    getNextPageParam: (last) => last.nextPageToken || undefined,
    placeholderData: (previous) => previous,
    enabled: open,
  })
  const names = new Map(
    facets.data?.pages.flatMap((page) =>
      page.options.map(
        (option) =>
          [
            option.id,
            dimension === 'assignee' ? personName(option.name) : option.name,
          ] as const
      )
    )
  )
  const entries = [...names]
  const options = entries
    .map(([value, name]) => ({
      value,
      label: name,
      // Two people with the same name are not the same person.
      hint: entries.some(([id, other]) => other === name && id !== value)
        ? personId(value)
        : undefined,
    }))
    .sort((a, b) => a.label.localeCompare(b.label))
  const footer = facets.error ? (
    <Note>
      Unable to load options.{' '}
      <Button
        variant='link'
        className='h-auto p-0'
        onClick={() => void facets.refetch()}
      >
        Try again
      </Button>
    </Note>
  ) : facets.isPending ? (
    <Note>Loading…</Note>
  ) : !options.length ? (
    <Note>
      {needle
        ? `No ${dimension} matches “${needle}”.`
        : `No ${dimension} in the synced work.`}
    </Note>
  ) : (
    facets.hasNextPage && (
      <div className='border-t p-1'>
        <Button
          variant='ghost'
          size='sm'
          className='w-full'
          disabled={facets.isFetchingNextPage}
          onClick={() => void facets.fetchNextPage()}
        >
          Load more
        </Button>
      </div>
    )
  )
  return {
    names,
    /** What FilterMenu needs to show them. */
    menu: {
      options,
      footer,
      open,
      onOpenChange: (next: boolean) => {
        setOpen(next)
        setSearch('')
      },
      search: { value: search, onChange: setSearch },
    },
  }
}

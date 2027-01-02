import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import type { WorkStationItem } from '@/gen/agents/v1/workstation_pb'
import { htmlText } from './html-text'
import { itemMessage } from './item-message'
import { UNCACHED, useStation } from './use-station'

export type WorkItem = {
  item?: WorkStationItem
  /** What a message about it starts with. Empty until the item is there. */
  message: string
  error: unknown
  retry: () => void
}

/** Reads an item for a chat about it, with the rights of whoever opens it. */
export function useWorkItem(id: string | undefined): WorkItem {
  const { client, prefix } = useStation()
  const { data, error, refetch } = useQuery({
    ...UNCACHED,
    queryKey: [...prefix, 'detail', id],
    queryFn: ({ signal }) => client.getItem({ id: id ?? '' }, { signal }),
    enabled: !!id,
    retry: false,
  })
  // A failed read may mean that the source was taken back.
  const item = error ? undefined : data?.item
  const message = useMemo(
    () =>
      item
        ? itemMessage(
            item,
            // Plane sends HTML, and the others send Markdown.
            item.provider === 'plane'
              ? htmlText(item.description)
              : item.description
          )
        : '',
    [item]
  )
  return { item, message, error, retry: () => void refetch() }
}

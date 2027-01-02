import { useMutation, useQuery, useQueryClient, type QueryMeta } from '@tanstack/react-query'
import {
  BarkDestinationSchema,
  BarkDestinationService,
  type BarkDestination,
} from '@/gen/agents/v1/bark_pb'
import { create } from '@bufbuild/protobuf'
import { makeClient } from './transport'

const client = makeClient(BarkDestinationService)

const KEY = ['bark-destinations'] as const

export function useBarkDestinations(meta?: QueryMeta) {
  return useQuery({
    meta,
    queryKey: KEY,
    queryFn: async (): Promise<BarkDestination[]> => {
      const res = await client.listBarkDestinations({})
      return res.destinations
    },
  })
}

export function useBarkDestination(id: string | undefined) {
  return useQuery({
    queryKey: [...KEY, id],
    enabled: Boolean(id),
    queryFn: async (): Promise<BarkDestination> => {
      const res = await client.getBarkDestination({ id: id! })
      if (!res.destination) throw new Error('bark destination not found')
      return res.destination
    },
  })
}

/** The editable, non-secret fields of a Bark Destination. */
export interface BarkDestinationInput {
  key: string
  name: string
  serverUrl: string
  outboundEnabled: boolean
  group: string
  level: string
  sound: string
  icon: string
  url: string
}

function toProto(input: BarkDestinationInput, id = ''): BarkDestination {
  return create(BarkDestinationSchema, {
    id,
    key: input.key,
    name: input.name,
    serverUrl: input.serverUrl,
    outboundEnabled: input.outboundEnabled,
    group: input.group,
    level: input.level,
    sound: input.sound,
    icon: input.icon,
    url: input.url,
  })
}

export function useCreateBarkDestination() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (
      input: BarkDestinationInput & {
        /** Write-only: encrypted at rest and never returned by the API. */
        deviceKey: string
      }
    ) => {
      const res = await client.createBarkDestination({
        destination: toProto(input),
        deviceKey: input.deviceKey,
      })
      if (!res.destination) throw new Error('create returned no destination')
      return res.destination
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useUpdateBarkDestination() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (input: BarkDestinationInput & { id: string }) => {
      const res = await client.updateBarkDestination({
        destination: toProto(input, input.id),
      })
      if (!res.destination) throw new Error('update returned no destination')
      return res.destination
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useRotateBarkDestinationCredential() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (input: { id: string; deviceKey: string }) => {
      const res = await client.rotateBarkDestinationCredential(input)
      if (!res.destination) throw new Error('rotate returned no destination')
      return res.destination
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

export function useSendBarkTestMessage() {
  return useMutation({
    mutationFn: async (input: { id: string; text?: string }) => {
      const res = await client.sendBarkTestMessage({
        id: input.id,
        text: input.text ?? '',
      })
      return res.destination
    },
  })
}

export function useDeleteBarkDestination() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (id: string) => {
      await client.deleteBarkDestination({ id })
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: KEY }),
  })
}

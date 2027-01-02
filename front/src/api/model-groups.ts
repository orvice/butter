import { useMutation, useQuery, useQueryClient, type QueryMeta } from '@tanstack/react-query'
import {
  ModelGroupMemberSchema,
  ModelGroupSchema,
  type ModelGroup as PbModelGroup,
} from '@/gen/agents/v1/agent_pb'
import { ModelGroupService } from '@/gen/agents/v1/agent_service_pb'
import type { ModelGroup } from '@/types/api'
import { create } from '@bufbuild/protobuf'
import { ConnectError } from '@connectrpc/connect'
import { makeClient } from './transport'

const client = makeClient(ModelGroupService)

function toProto(group: ModelGroup): PbModelGroup {
  return create(ModelGroupSchema, {
    groupId: group.group_id,
    name: group.name,
    members: (group.members ?? []).map((member) =>
      create(ModelGroupMemberSchema, {
        provider: member.provider,
        model: member.model,
      })
    ),
    firstOutputTimeoutSeconds: group.first_output_timeout_seconds ?? 0,
  })
}

function fromProto(group: PbModelGroup): ModelGroup {
  return {
    group_id: group.groupId,
    name: group.name,
    members: group.members.map((member) => ({
      provider: member.provider,
      model: member.model,
    })),
    first_output_timeout_seconds: group.firstOutputTimeoutSeconds || undefined,
    workspace_id: group.workspaceId || undefined,
  }
}

export function connectErrorMessage(error: unknown): string {
  if (error instanceof ConnectError && error.rawMessage.length > 0) {
    return error.rawMessage
  }
  if (error instanceof Error && error.message) {
    return error.message
  }
  return 'Something went wrong'
}

async function listModelGroups(): Promise<{ model_groups: ModelGroup[] }> {
  const res = await client.listModelGroups({})
  return { model_groups: res.modelGroups.map(fromProto) }
}

async function getModelGroup(
  groupId: string
): Promise<{ model_group: ModelGroup }> {
  const res = await client.getModelGroup({ groupId })
  if (!res.modelGroup) throw new Error('not found')
  return { model_group: fromProto(res.modelGroup) }
}

async function createModelGroup(
  model_group: ModelGroup
): Promise<{ model_group: ModelGroup }> {
  const res = await client.createModelGroup({
    modelGroup: toProto(model_group),
  })
  if (!res.modelGroup) throw new Error('create returned no group')
  return { model_group: fromProto(res.modelGroup) }
}

async function updateModelGroup(
  model_group: ModelGroup
): Promise<{ model_group: ModelGroup }> {
  const res = await client.updateModelGroup({
    modelGroup: toProto(model_group),
  })
  if (!res.modelGroup) throw new Error('update returned no group')
  return { model_group: fromProto(res.modelGroup) }
}

async function deleteModelGroup(groupId: string): Promise<void> {
  await client.deleteModelGroup({ groupId })
}

export function useModelGroups(meta?: QueryMeta) {
  return useQuery({ meta, queryKey: ['model-groups'], queryFn: listModelGroups })
}

export function useModelGroup(groupId: string) {
  return useQuery({
    queryKey: ['model-groups', groupId],
    queryFn: () => getModelGroup(groupId),
    enabled: !!groupId,
  })
}

export function useCreateModelGroup() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: createModelGroup,
    onSuccess: () => qc.invalidateQueries({ queryKey: ['model-groups'] }),
  })
}

export function useUpdateModelGroup() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: updateModelGroup,
    onSuccess: (_data, group) => {
      qc.invalidateQueries({ queryKey: ['model-groups'] })
      qc.invalidateQueries({ queryKey: ['model-groups', group.group_id] })
    },
  })
}

export function useDeleteModelGroup() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: deleteModelGroup,
    onSuccess: () => qc.invalidateQueries({ queryKey: ['model-groups'] }),
  })
}

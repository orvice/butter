import { z } from 'zod'
import type { ModelGroup, ModelGroupMember } from '@/types/api'

// Pure seam between the model-group form and wire-level ModelGroup (issue #553).
// Tested without DOM or react-hook-form.

export const GROUP_NAME_REQUIRED_MESSAGE = 'Name is required'
export const AT_LEAST_ONE_MEMBER_MESSAGE = 'At least one member is required'
export const PROVIDER_REQUIRED_MESSAGE = 'Provider is required'
export const MODEL_REQUIRED_MESSAGE = 'Model is required'
export const DUPLICATE_MEMBER_MESSAGE =
  'Each provider and model pair can appear only once'
export const FIRST_OUTPUT_TIMEOUT_MESSAGE =
  'First-output timeout must be a whole number from 0 to 3,600 seconds'

export const DEFAULT_FIRST_OUTPUT_TIMEOUT_SECONDS = 60
export const MAX_FIRST_OUTPUT_TIMEOUT_SECONDS = 3600
export const GROUP_REF_PREFIX = 'group:'

export interface MemberRowValues {
  provider: string
  model: string
}

export interface ModelGroupFormValues {
  name: string
  firstOutputTimeoutSeconds: string
  members: MemberRowValues[]
}

export const memberRowSchema = z.object({
  provider: z.string().trim().min(1, PROVIDER_REQUIRED_MESSAGE),
  model: z.string().trim().min(1, MODEL_REQUIRED_MESSAGE),
})

function validateNoDuplicateMembers(
  members: MemberRowValues[],
  ctx: z.RefinementCtx
) {
  const seen = new Set<string>()
  for (let i = 0; i < members.length; i++) {
    const key = memberPairKey(members[i].provider, members[i].model)
    if (!key) continue
    if (seen.has(key)) {
      ctx.addIssue({
        code: 'custom',
        path: ['members', i, 'model'],
        message: DUPLICATE_MEMBER_MESSAGE,
      })
      return
    }
    seen.add(key)
  }
}

export const membersSchema = z
  .array(memberRowSchema)
  .min(1, AT_LEAST_ONE_MEMBER_MESSAGE)
  .superRefine(validateNoDuplicateMembers)

export const modelGroupFormSchema = z
  .object({
    name: z.string().trim().min(1, GROUP_NAME_REQUIRED_MESSAGE),
    firstOutputTimeoutSeconds: z
      .string()
      .trim()
      .refine(
        (value) => parseFirstOutputTimeoutSeconds(value) !== 'invalid',
        FIRST_OUTPUT_TIMEOUT_MESSAGE
      ),
    members: membersSchema,
  })
  .superRefine((values, ctx) => validateNoDuplicateMembers(values.members, ctx))

export function memberPairKey(provider: string, model: string): string {
  const p = provider.trim()
  const m = model.trim()
  if (!p || !m) return ''
  return `${p}\u0000${m}`
}

export function hasDuplicateMemberPair(
  members: readonly MemberRowValues[]
): boolean {
  const seen = new Set<string>()
  for (const member of members) {
    const key = memberPairKey(member.provider, member.model)
    if (!key) continue
    if (seen.has(key)) return true
    seen.add(key)
  }
  return false
}

export function blankMemberRow(): MemberRowValues {
  return { provider: '', model: '' }
}

export function groupRef(groupId: string): string {
  return `${GROUP_REF_PREFIX}${groupId}`
}

export function parseFirstOutputTimeoutSeconds(
  input: string
): number | 'invalid' {
  const trimmed = input.trim()
  if (trimmed === '') return 0
  if (!/^\d+$/.test(trimmed)) return 'invalid'
  const value = Number(trimmed)
  if (value > MAX_FIRST_OUTPUT_TIMEOUT_SECONDS) return 'invalid'
  return value
}

export function formatFirstOutputTimeoutSeconds(seconds?: number): string {
  if (seconds === undefined || seconds === 0) return ''
  return String(seconds)
}

export function membersToRows(members?: ModelGroupMember[]): MemberRowValues[] {
  return (members ?? []).map((member) => ({
    provider: member.provider ?? '',
    model: member.model ?? '',
  }))
}

export function rowsToMembers(
  rows: readonly MemberRowValues[]
): ModelGroupMember[] {
  return rows.map((row) => ({
    provider: row.provider,
    model: row.model,
  }))
}

export function groupToFormValues(group?: ModelGroup): ModelGroupFormValues {
  return {
    name: group?.name ?? '',
    firstOutputTimeoutSeconds: formatFirstOutputTimeoutSeconds(
      group?.first_output_timeout_seconds
    ),
    members:
      group?.members && group.members.length > 0
        ? membersToRows(group.members)
        : [blankMemberRow()],
  }
}

export function formValuesToModelGroup(
  values: ModelGroupFormValues,
  existing?: ModelGroup
): ModelGroup {
  const timeout = parseFirstOutputTimeoutSeconds(
    values.firstOutputTimeoutSeconds
  )
  return {
    group_id: existing?.group_id ?? '',
    name: values.name.trim(),
    members: rowsToMembers(values.members),
    first_output_timeout_seconds: timeout === 'invalid' ? 0 : timeout,
    workspace_id: existing?.workspace_id,
  }
}

export function reorderMembers<T>(
  list: readonly T[],
  from: number,
  to: number
): T[] {
  if (to < 0 || to >= list.length || from < 0 || from >= list.length) {
    return [...list]
  }
  const next = [...list]
  const [item] = next.splice(from, 1)
  next.splice(to, 0, item)
  return next
}

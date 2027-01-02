import {
  QuotaResource,
  WorkspaceUsageSchema,
  type QuotaUsageSchema,
} from '@/gen/agents/v1/quota_pb'
import { create, type MessageInitShape } from '@bufbuild/protobuf'
import { describe, expect, it } from 'vitest'
import type { Limit } from '@/lib/quota'
import { draftOf, isChanged, limitOfDraft, lowered } from './limits'

const { WORKSPACES_PER_USER, AGENTS, SKILLS, STORAGE_BYTES } = QuotaResource
const MIB = 1024 ** 2
const GIB = 1024 ** 3

describe('a draft of a limit', () => {
  it.each([
    [GIB, '1', 'GiB'],
    [1.5 * GIB, '1.5', 'GiB'],
    [200 * MIB, '200', 'MiB'],
    [0, '0', 'GiB'],
    // Set by another client, and in no unit a short number.
    [123_456_789, '117.738', 'MiB'],
  ])('shows %i bytes as %s %s', (bytes, amount, unit) => {
    expect(draftOf(STORAGE_BYTES, bytes)).toEqual({
      choice: 'max',
      amount,
      unit,
    })
  })

  it('suggests the recommended value where there is no limit', () => {
    expect(draftOf(AGENTS, null)).toMatchObject({
      choice: 'unlimited',
      amount: '50',
    })
    expect(draftOf(STORAGE_BYTES, undefined)).toEqual({
      choice: 'global',
      amount: '1',
      unit: 'GiB',
    })
  })

  it('becomes a limit in bytes or in numbers', () => {
    const size = { choice: 'max', amount: '2,5', unit: 'MiB' } as const
    expect(limitOfDraft(STORAGE_BYTES, size)).toBe(2.5 * MIB)
    expect(limitOfDraft(AGENTS, { ...size, amount: '0' })).toBe(0)
    expect(limitOfDraft(AGENTS, { ...size, choice: 'unlimited' })).toBeNull()
    expect(limitOfDraft(AGENTS, { ...size, choice: 'global' })).toBeUndefined()
  })

  it('is a change only if it differs', () => {
    const before = 123_456_789
    const draft = draftOf(STORAGE_BYTES, before)
    // What the page rounds is not a change.
    expect(isChanged(STORAGE_BYTES, before, draft)).toBe(false)
    expect(isChanged(STORAGE_BYTES, before, undefined)).toBe(false)
    expect(isChanged(STORAGE_BYTES, before, { ...draft, amount: '118' })).toBe(
      true
    )
    // The same size in the other unit.
    expect(
      isChanged(STORAGE_BYTES, GIB, {
        choice: 'max',
        amount: '1024',
        unit: 'MiB',
      })
    ).toBe(false)
    // The value of the global limit, but of its own.
    expect(isChanged(AGENTS, undefined, draftOf(AGENTS, null))).toBe(true)
  })
})

describe('lowered', () => {
  const usage = (
    resource: QuotaResource,
    used: number
  ): MessageInitShape<typeof QuotaUsageSchema> => ({
    limit: { resource },
    used: BigInt(used),
  })
  const workspace = (
    name: string,
    ...used: MessageInitShape<typeof QuotaUsageSchema>[]
  ) =>
    create(WorkspaceUsageSchema, {
      workspaceId: `id-${name}`,
      workspaceName: name,
      usage: used,
    })
  const names = (
    changes: Array<{ resource: QuotaResource; from: Limit; to: Limit }>,
    workspaces: ReturnType<typeof workspace>[]
  ) =>
    lowered(changes, workspaces).map(({ resource, over }) => [
      resource,
      over.map(({ name, used }) => `${name} ${used}`),
    ])

  const acme = workspace('Acme', usage(AGENTS, 30), usage(SKILLS, 2))
  const beta = workspace('Beta', usage(AGENTS, 20), usage(SKILLS, 9))

  it('lists for each limit who uses more than it allows', () => {
    expect(
      names(
        [
          { resource: AGENTS, from: 50, to: 20 },
          { resource: SKILLS, from: null, to: 1 },
        ],
        [acme, beta]
      )
    ).toEqual([
      [AGENTS, ['Acme 30']],
      [SKILLS, ['Acme 2', 'Beta 9']],
    ])
  })

  it('leaves out what is raised, and what nobody exceeds', () => {
    expect(
      names(
        [
          { resource: AGENTS, from: 10, to: 20 },
          { resource: SKILLS, from: 10, to: 9 },
          { resource: STORAGE_BYTES, from: 10, to: null },
        ],
        [acme, beta]
      )
    ).toEqual([])
  })

  it('always names the limit for users, whom nobody can list', () => {
    expect(
      names([{ resource: WORKSPACES_PER_USER, from: 5, to: 3 }], [])
    ).toEqual([[WORKSPACES_PER_USER, []]])
    expect(
      names([{ resource: WORKSPACES_PER_USER, from: 3, to: 5 }], [])
    ).toEqual([])
  })
})

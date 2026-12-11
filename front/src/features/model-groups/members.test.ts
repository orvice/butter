import { describe, expect, it } from 'vitest'
import {
  AT_LEAST_ONE_MEMBER_MESSAGE,
  DUPLICATE_MEMBER_MESSAGE,
  FIRST_OUTPUT_TIMEOUT_MESSAGE,
  GROUP_NAME_REQUIRED_MESSAGE,
  MODEL_REQUIRED_MESSAGE,
  PROVIDER_REQUIRED_MESSAGE,
  blankMemberRow,
  formValuesToModelGroup,
  formatFirstOutputTimeoutSeconds,
  groupRef,
  groupToFormValues,
  hasDuplicateMemberPair,
  memberPairKey,
  membersSchema,
  modelGroupFormSchema,
  membersToRows,
  parseFirstOutputTimeoutSeconds,
  reorderMembers,
  rowsToMembers,
} from './members'

describe('groupRef', () => {
  it('prefixes the stable group id', () => {
    expect(groupRef('abc-123')).toBe('group:abc-123')
  })
})

describe('parseFirstOutputTimeoutSeconds', () => {
  it('treats blank as server default (zero on the wire)', () => {
    expect(parseFirstOutputTimeoutSeconds('')).toBe(0)
    expect(parseFirstOutputTimeoutSeconds('   ')).toBe(0)
  })

  it('accepts zero through the maximum', () => {
    expect(parseFirstOutputTimeoutSeconds('0')).toBe(0)
    expect(parseFirstOutputTimeoutSeconds('60')).toBe(60)
    expect(parseFirstOutputTimeoutSeconds('3600')).toBe(3600)
  })

  it('rejects non-integers and values above the cap', () => {
    expect(parseFirstOutputTimeoutSeconds('60.5')).toBe('invalid')
    expect(parseFirstOutputTimeoutSeconds('3601')).toBe('invalid')
    expect(parseFirstOutputTimeoutSeconds('-1')).toBe('invalid')
    expect(parseFirstOutputTimeoutSeconds('abc')).toBe('invalid')
  })
})

describe('formatFirstOutputTimeoutSeconds', () => {
  it('maps unset or zero to an empty field', () => {
    expect(formatFirstOutputTimeoutSeconds(undefined)).toBe('')
    expect(formatFirstOutputTimeoutSeconds(0)).toBe('')
  })

  it('stringifies configured timeouts', () => {
    expect(formatFirstOutputTimeoutSeconds(120)).toBe('120')
  })
})

describe('member pairs', () => {
  it('keys provider and model case-sensitively as entered', () => {
    expect(memberPairKey('openai', 'gpt-4o')).toBe('openai\u0000gpt-4o')
  })

  it('detects duplicate provider/model pairs only', () => {
    expect(
      hasDuplicateMemberPair([
        { provider: 'openai', model: 'gpt-4o' },
        { provider: 'gemini', model: 'gpt-4o' },
      ])
    ).toBe(false)
    expect(
      hasDuplicateMemberPair([
        { provider: 'openai', model: 'gpt-4o' },
        { provider: 'openai', model: 'gpt-4o' },
      ])
    ).toBe(true)
  })
})

describe('reorderMembers', () => {
  it('moves a member without dropping entries', () => {
    expect(reorderMembers(['a', 'b', 'c'], 1, 0)).toEqual(['b', 'a', 'c'])
    expect(reorderMembers(['a', 'b', 'c'], 0, 2)).toEqual(['b', 'c', 'a'])
  })

  it('no-ops when the target index is out of range', () => {
    expect(reorderMembers(['a', 'b'], -1, 0)).toEqual(['a', 'b'])
    expect(reorderMembers(['a', 'b'], 0, 5)).toEqual(['a', 'b'])
  })
})

describe('membersToRows and rowsToMembers', () => {
  it('round-trips member order', () => {
    const members = [
      { provider: 'openai', model: 'gpt-4o' },
      { provider: 'openai', model: 'gpt-4.1' },
    ]
    expect(rowsToMembers(membersToRows(members))).toEqual(members)
  })
})

describe('groupToFormValues and formValuesToModelGroup', () => {
  it('maps an existing group into editable values', () => {
    expect(
      groupToFormValues({
        group_id: 'id-1',
        name: 'Primary',
        members: [{ provider: 'openai', model: 'gpt-4o' }],
        first_output_timeout_seconds: 90,
      })
    ).toEqual({
      name: 'Primary',
      firstOutputTimeoutSeconds: '90',
      members: [{ provider: 'openai', model: 'gpt-4o' }],
    })
  })

  it('builds a wire group preserving the stable id on update', () => {
    const existing = {
      group_id: 'id-1',
      name: 'Old',
      members: [{ provider: 'openai', model: 'gpt-4o' }],
    }
    expect(
      formValuesToModelGroup(
        {
          name: 'New',
          firstOutputTimeoutSeconds: '',
          members: [
            { provider: 'openai', model: 'gpt-4o' },
            { provider: 'gemini', model: 'gemini-pro' },
          ],
        },
        existing
      )
    ).toEqual({
      group_id: 'id-1',
      name: 'New',
      members: [
        { provider: 'openai', model: 'gpt-4o' },
        { provider: 'gemini', model: 'gemini-pro' },
      ],
      first_output_timeout_seconds: 0,
      workspace_id: undefined,
    })
  })
})

describe('modelGroupFormSchema', () => {
  it('requires a display name and at least one member', () => {
    const result = modelGroupFormSchema.safeParse({
      name: '',
      firstOutputTimeoutSeconds: '',
      members: [],
    })
    expect(result.success).toBe(false)
    if (result.success) return
    expect(
      result.error.issues.some((i) => i.message === GROUP_NAME_REQUIRED_MESSAGE)
    ).toBe(true)
    expect(
      result.error.issues.some((i) => i.message === AT_LEAST_ONE_MEMBER_MESSAGE)
    ).toBe(true)
  })

  it('flags invalid timeouts', () => {
    const result = modelGroupFormSchema.safeParse({
      name: 'G',
      firstOutputTimeoutSeconds: '99999',
      members: [{ provider: 'openai', model: 'gpt-4o' }],
    })
    expect(result.success).toBe(false)
    if (result.success) return
    expect(
      result.error.issues.some(
        (i) => i.message === FIRST_OUTPUT_TIMEOUT_MESSAGE
      )
    ).toBe(true)
  })

  it('rejects duplicate provider/model pairs', () => {
    const result = modelGroupFormSchema.safeParse({
      name: 'G',
      firstOutputTimeoutSeconds: '',
      members: [
        { provider: 'openai', model: 'gpt-4o' },
        { provider: 'openai', model: 'gpt-4o' },
      ],
    })
    expect(result.success).toBe(false)
    if (result.success) return
    expect(
      result.error.issues.some((i) => i.message === DUPLICATE_MEMBER_MESSAGE)
    ).toBe(true)
  })
})

describe('membersSchema', () => {
  it('requires provider and model on each row', () => {
    const result = membersSchema.safeParse([blankMemberRow()])
    expect(result.success).toBe(false)
    if (result.success) return
    expect(
      result.error.issues.some((i) => i.message === PROVIDER_REQUIRED_MESSAGE)
    ).toBe(true)
    expect(
      result.error.issues.some((i) => i.message === MODEL_REQUIRED_MESSAGE)
    ).toBe(true)
  })
})

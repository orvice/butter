import type { Agent } from '@/types/api'
import { describe, expect, it } from 'vitest'
import { groupRef } from '@/features/model-groups/members'
import {
  chatModelRefSelectOptions,
  chatSelectValue,
  storedRefFromChatSelect,
} from '@/features/model-groups/model-ref-options'
import { chatModelOptions, supportsChatModelOverride } from './model-selector'

describe('chat model selection', () => {
  it('uses aliases, falls back to names, deduplicates and sorts the catalog', () => {
    expect(
      chatModelOptions([
        {
          name: 'Provider',
          type: 'openai',
          models: [
            { name: 'z-model', alias: 'fast' },
            { name: 'a-model' },
            { name: '' },
          ],
        },
        {
          name: 'Duplicate',
          type: 'openai',
          models: [{ name: 'other', alias: 'fast' }],
        },
      ])
    ).toEqual([
      { value: 'a-model', label: 'a-model', provider: 'Provider' },
      { value: 'fast', label: 'fast', provider: 'Provider' },
    ])
    expect(chatModelOptions()).toEqual([])
  })

  it('lists workspace model groups beside single models', () => {
    const providers = [
      {
        name: 'Provider',
        type: 'openai',
        models: [{ name: 'model-fast', alias: 'fast' }],
      },
    ]
    const groups = [{ group_id: 'g1', name: 'Primary', members: [] }]
    expect(chatModelRefSelectOptions(providers, groups)).toMatchObject({
      groups: [{ value: groupRef('g1'), label: 'Primary', kind: 'group' }],
      models: [{ value: 'fast', kind: 'model' }],
    })
    expect(chatSelectValue(groupRef('g1'))).toBe(groupRef('g1'))
    expect(storedRefFromChatSelect(groupRef('g1'))).toBe(groupRef('g1'))
  })

  it('keeps a missing group ref visible as unavailable', () => {
    const stale = groupRef('deleted')
    const { unavailable } = chatModelRefSelectOptions([], [], stale)
    expect(unavailable?.value).toBe(stale)
    expect(unavailable?.unavailable).toBe(true)
  })

  it('offers overrides only for LLM agents, including legacy unspecified types', () => {
    const agent: Agent = { name: 'Agent' }
    expect(supportsChatModelOverride(undefined)).toBe(false)
    expect(supportsChatModelOverride(agent)).toBe(true)
    for (const type of ['AGENT_TYPE_LLM', 'AGENT_TYPE_UNSPECIFIED'] as const) {
      expect(supportsChatModelOverride({ ...agent, type })).toBe(true)
    }
    for (const type of [
      'AGENT_TYPE_PI',
      'AGENT_TYPE_CURSOR',
      'AGENT_TYPE_WORKFLOW',
      'AGENT_TYPE_SEQUENTIAL',
      'AGENT_TYPE_PARALLEL',
      'AGENT_TYPE_LOOP',
    ] as const) {
      expect(supportsChatModelOverride({ ...agent, type })).toBe(false)
    }
  })
})

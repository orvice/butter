import { describe, expect, it } from 'vitest'
import { groupRef } from './members'
import {
  agentModelSelectOptions,
  chatModelRefSelectOptions,
  chatSelectValue,
  groupOptionsFromCatalog,
  labelForModelRef,
  modelOptionsFromProviders,
  refIsKnown,
  storedRefFromChatSelect,
  unavailableModelRefOption,
} from './model-ref-options'

describe('modelOptionsFromProviders', () => {
  it('uses aliases, falls back to names, deduplicates and sorts', () => {
    expect(
      modelOptionsFromProviders([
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
      expect.objectContaining({
        value: 'a-model',
        label: 'a-model',
        kind: 'model',
        provider: 'Provider',
      }),
      expect.objectContaining({
        value: 'fast',
        label: 'fast',
        kind: 'model',
        provider: 'Provider',
      }),
    ])
    expect(modelOptionsFromProviders()).toEqual([])
  })
})

describe('groupOptionsFromCatalog', () => {
  it('emits group refs sorted by display name', () => {
    expect(
      groupOptionsFromCatalog([
        { group_id: 'b', name: 'Zeta', members: [] },
        { group_id: 'a', name: 'Alpha', members: [] },
      ])
    ).toEqual([
      {
        value: groupRef('a'),
        label: 'Alpha',
        kind: 'group',
        description: 'Model group',
      },
      {
        value: groupRef('b'),
        label: 'Zeta',
        kind: 'group',
        description: 'Model group',
      },
    ])
  })
})

describe('refIsKnown', () => {
  const providers = [
    {
      name: 'P',
      type: 'openai',
      models: [{ name: 'm', alias: 'fast' }],
    },
  ]
  const groups = [{ group_id: 'g1', name: 'Primary', members: [] }]

  it('recognizes models and group refs', () => {
    expect(refIsKnown('fast', providers, groups)).toBe(true)
    expect(refIsKnown(groupRef('g1'), providers, groups)).toBe(true)
    expect(refIsKnown('missing', providers, groups)).toBe(false)
    expect(refIsKnown(groupRef('gone'), providers, groups)).toBe(false)
  })
})

describe('unavailable saved refs', () => {
  const providers = [
    {
      name: 'P',
      type: 'openai',
      models: [{ name: 'm', alias: 'fast' }],
    },
  ]

  it('appends an unavailable option for agent select', () => {
    const options = agentModelSelectOptions(providers, [], groupRef('dead'))
    expect(options[options.length - 1]).toEqual(
      unavailableModelRefOption(groupRef('dead'))
    )
  })

  it('surfaces unavailable chat override separately from catalog', () => {
    const { unavailable, groups, models } = chatModelRefSelectOptions(
      providers,
      [{ group_id: 'g1', name: 'G', members: [] }],
      'stale-model'
    )
    expect(unavailable).toEqual(unavailableModelRefOption('stale-model'))
    expect(groups).toHaveLength(1)
    expect(models).toHaveLength(1)
  })
})

describe('chat select encoding', () => {
  it('round-trips model and group refs', () => {
    expect(chatSelectValue('')).toBe('__agent_default__')
    expect(storedRefFromChatSelect('__agent_default__')).toBe('')
    expect(chatSelectValue('fast')).toBe('model:fast')
    expect(storedRefFromChatSelect('model:fast')).toBe('fast')
    expect(chatSelectValue(groupRef('abc'))).toBe(groupRef('abc'))
    expect(storedRefFromChatSelect(groupRef('abc'))).toBe(groupRef('abc'))
  })
})

describe('labelForModelRef', () => {
  it('resolves group display names', () => {
    expect(
      labelForModelRef(
        groupRef('g1'),
        [],
        [{ group_id: 'g1', name: 'Failover', members: [] }]
      )
    ).toBe('Failover')
  })
})

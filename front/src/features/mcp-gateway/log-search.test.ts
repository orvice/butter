import { describe, expect, it } from 'vitest'
import { parseLogSearch } from './log-search'

describe('parseLogSearch', () => {
  it('keeps the filters it knows', () => {
    const search = {
      key: 'key-1',
      server: 'notion',
      tool: 'search',
      result: 'tool_error',
      from: '2026-12-01T00:00:00.000Z',
      to: '2026-12-02T00:00:00.000Z',
    }
    expect(parseLogSearch({ ...search, page: 2 })).toEqual(search)
  })

  it('reads what the router took for a number', () => {
    expect(parseLogSearch({ tool: 42 }).tool).toBe('42')
  })

  it('drops what makes no sense', () => {
    expect(
      parseLogSearch({
        key: '',
        server: ['a'],
        result: 'constructor',
        from: 'yesterday',
        to: null,
      })
    ).toEqual({})
  })
})

import { describe, expect, it } from 'vitest'
import { slugify } from './workspace-slug'

describe('slugify', () => {
  it.each([
    ['My Team', 'my-team'],
    ['gith_octocat', 'gith-octocat'],
    ["  Ann's -- workspace! ", 'ann-s-workspace'],
    ['我的工作区', ''],
    ['研发 R&D', 'r-d'],
  ])('%s', (name, slug) => {
    expect(slugify(name)).toBe(slug)
  })
})

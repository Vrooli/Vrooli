import { describe, expect, it } from 'vitest'
import { distDirForVariant } from './dist-path.js'

describe('distDirForVariant', () => {
  it('selects the canonical live output for the live instance', () => {
    expect(distDirForVariant('live')).toBe('./dist-live')
    expect(distDirForVariant('')).toBe('./dist-live')
  })

  it('selects an isolated output for each candidate variant', () => {
    expect(distDirForVariant('dc1-slice')).toBe('./dist-dc1-slice')
    expect(distDirForVariant('pp5_discovery')).toBe('./dist-pp5_discovery')
  })

  it.each(['../live', 'live/../candidate', '/tmp/dist', 'unsafe space'])('rejects a path-shaped variant %s', (variant) => {
    expect(() => distDirForVariant(variant)).toThrow(/Invalid VROOLI_VARIANT/)
  })
})

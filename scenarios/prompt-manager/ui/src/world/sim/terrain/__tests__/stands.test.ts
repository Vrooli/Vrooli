import { describe, expect, it } from 'vitest'
import { tuning } from '../../../config'
import { hashString } from '../../rng'
import { SWEEP_SEEDS } from '../../__tests__/seeds'
import { standMask } from '../stands'
import { makeWorld } from '../../__tests__/fixtures'

function relativeRegionalDensityVariance(state: ReturnType<typeof makeWorld>): number {
  const trees = state.decor.filter((spot) => spot.kind === 'tree')
  const tile = 12
  const radius = state.terrain.radius
  const bins = new Map<number, number>()
  const columns = Math.ceil(radius * 2 / tile)
  for (let row = 0; row < columns; row += 1) for (let col = 0; col < columns; col += 1) {
    const x = -radius + (col + 0.5) * tile
    const z = -radius + (row + 0.5) * tile
    if (Math.hypot(x, z) <= radius) bins.set(row * columns + col, 0)
  }
  for (const tree of trees) {
    const col = Math.floor((tree.position[0] + radius) / tile)
    const row = Math.floor((tree.position[1] + radius) / tile)
    const key = row * columns + col
    if (bins.has(key)) bins.set(key, (bins.get(key) ?? 0) + 1)
  }
  const counts = [...bins.values()]
  expect(counts.length).toBeGreaterThan(2)
  const mean = counts.reduce((sum, count) => sum + count, 0) / counts.length
  const variance = counts.reduce((sum, count) => sum + (count - mean) ** 2, 0) / counts.length
  return variance / (mean * mean)
}

describe('vegetation stands', () => {
  it.each(SWEEP_SEEDS)('has greater relative regional tree-density variation than uniform scatter at seed %i', (seed) => {
    const clustered = relativeRegionalDensityVariance(makeWorld({ teams: 5, agents: 25, seed, treeVariants: 3 }))
    const uniform = relativeRegionalDensityVariance(makeWorld({ teams: 5, agents: 25, seed, tuning: { ...tuning, layout: { ...tuning.layout, stands: { ...tuning.layout.stands, floor: 1 } } }, treeVariants: 3 }))
    expect(clustered).toBeGreaterThan(uniform)
  })

  it.each(SWEEP_SEEDS)('is bounded, repeatable, and species-specific at seed %i', (seed) => {
    const oak = hashString(`stand:${seed}:oak`)
    const pine = hashString(`stand:${seed}:pine`)
    let different = 0
    for (let index = 0; index < 1000; index += 1) {
      const x = index % 40 - 20
      const z = Math.floor(index / 40) - 12
      const value = standMask(x, z, oak, tuning.layout.stands)
      expect(value).toBeGreaterThanOrEqual(tuning.layout.stands.floor)
      expect(value).toBeLessThanOrEqual(1)
      expect(value).toBe(standMask(x, z, oak, tuning.layout.stands))
      if (value !== standMask(x, z, pine, tuning.layout.stands)) different += 1
      expect(standMask(x, z, oak, { ...tuning.layout.stands, floor: 1 })).toBe(1)
    }
    expect(different).toBeGreaterThan(0)
  })
})

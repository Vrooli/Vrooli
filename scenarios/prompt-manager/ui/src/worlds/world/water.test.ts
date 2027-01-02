import { describe, expect, it } from 'vitest'
import { layoutSeats } from './geometry'
import {
  freeWaterPoint,
  isWaterPoint,
  pickWaterKind,
  waterCreatureDelay,
  waterCreatureSwimTime,
  waterCreatureWeights,
} from './water'

describe('water visitors', () => {
  it('keeps fish common, dolphins occasional and whales rare', () => {
    expect(pickWaterKind(0.1)).toBe('fish')
    expect(pickWaterKind(0.8)).toBe('dolphin')
    expect(pickWaterKind(0.99)).toBe('whale')
    expect(waterCreatureWeights.fish).toBeGreaterThan(waterCreatureWeights.dolphin)
    expect(waterCreatureWeights.dolphin).toBeGreaterThan(waterCreatureWeights.whale)
    expect(waterCreatureDelay('fish', 1)).toBeLessThan(waterCreatureDelay('whale', 1))
    expect(waterCreatureSwimTime('fish', 1)).toBeLessThan(waterCreatureSwimTime('whale', 1))
  })

  it('keeps open-water points outside every island for small and large worlds', () => {
    for (const agents of [1, 5, 20, 100]) {
      const islands = layoutSeats(Array.from({ length: agents }, (_, index) => `agent-${index}`))
      for (let seed = 1; seed <= 24; seed++) {
        const point = freeWaterPoint(seed, islands)
        expect(isWaterPoint(point, islands), `seed ${seed} agents ${agents}`).toBe(true)
      }
    }
  })
})

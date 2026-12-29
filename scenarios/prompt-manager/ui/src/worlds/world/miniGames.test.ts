import { describe, expect, it } from 'vitest'
import { createConstellationDeck, createHoneyCells, miniGameMeta, nextFireflySequence } from './miniGames'

describe('hidden mini-games', () => {
  it('builds a paired constellation deck and unique honey cells', () => {
    const deck = createConstellationDeck(() => 0.42)
    expect(deck).toHaveLength(6)
    expect([...deck].sort()).toEqual(['✦', '✦', '✧', '✧', '❖', '❖'])
    const honey = createHoneyCells(() => 0.31, 3)
    expect(honey).toHaveLength(3)
    expect(new Set(honey).size).toBe(3)
    expect(honey.every(cell => cell >= 0 && cell < 9)).toBe(true)
  })

  it('grows the firefly pattern by one and defines one game per world', () => {
    expect(nextFireflySequence([], () => 0.1)).toHaveLength(2)
    expect(nextFireflySequence([0, 1], () => 0.9)).toEqual([0, 1, 3])
    expect(Object.keys(miniGameMeta).sort()).toEqual(['honeywood', 'meadow', 'orbit'])
  })
})

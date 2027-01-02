import { describe, expect, it } from 'vitest'
import {
  BUNNY_MAX,
  BUNNY_MIN,
  SHIELD_FLOOR,
  SHIELD_START,
  applyAnswer,
  applyBunnyCaught,
  applyZap,
  defaultVitality,
  matchAskActor,
} from './vitality'

describe('world vitality', () => {
  it('restores two bunnies per observed answer and never exceeds twelve', () => {
    const start = { ...defaultVitality(), bunnies: 5 }
    const next = applyAnswer(start, 'meadow', [], 1)
    expect(next.bunnies).toBe(7)
    expect(next.answered).toBe(1)
    const capped = applyAnswer({ ...start, bunnies: 11 }, 'meadow', [], 2)
    expect(capped.bunnies).toBe(BUNNY_MAX)
    expect(capped.answered).toBe(2)
  })

  it('lowers bunnies one at a time down to a floor of two', () => {
    let state = { ...defaultVitality(), bunnies: 3 }
    state = applyBunnyCaught(state)
    expect(state.bunnies).toBe(BUNNY_MIN)
    expect(applyBunnyCaught(state)).toBe(state)
  })

  it('zaps shields by five down to ten and restores thirty per answer up to full', () => {
    let state = defaultVitality()
    const result = applyZap(state, 'nova')
    expect(result.shield).toBe(SHIELD_START - 5)
    state = result.state
    for (let index = 0; index < 30; index++) {
      state = applyZap(state, 'nova').state
    }
    expect(state.shields.nova).toBe(SHIELD_FLOOR)
    const answered = applyAnswer(state, 'orbit', ['nova'], 1)
    expect(answered.shields.nova).toBe(SHIELD_FLOOR + 30)
    const full = applyAnswer(answered, 'orbit', ['nova'], 5)
    expect(full.shields.nova).toBe(SHIELD_START)
    expect(full.answered).toBe(6)
  })

  it('matches attention senders to agents by name, partial name or team', () => {
    const actors = [
      { id: 'aquila', name: 'Aquila Launch Coordinator', teamName: 'Aquila Commercial Release' },
      { id: 'brand', name: 'Brand Manager', teamName: 'Marketing Crew' },
      { id: 'pip', name: 'Pip Researcher', teamName: 'Research' },
    ]
    expect(matchAskActor({ sender: 'Aquila Launch Coordinator' }, actors)?.id).toBe('aquila')
    expect(matchAskActor({ sender: 'Pip' }, actors)?.id).toBe('pip')
    expect(matchAskActor({ sender: 'Marketing Crew run' }, actors)?.id).toBe('brand')
    expect(matchAskActor({ sender: 'Unknown visitor' }, actors)).toBeUndefined()
  })
})

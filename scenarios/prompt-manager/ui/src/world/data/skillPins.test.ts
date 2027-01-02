import { describe, expect, it } from 'vitest'
import { readSkillPins, writeSkillPins } from './skillPins'

function storageWith(initial?: string) {
  const values = new Map<string, string>()
  if (initial !== undefined) values.set('library.skill-pins.v1', initial)
  return {
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => { values.set(key, value) },
  }
}

describe('skill pins', () => {
  it('persists unique bounded pins and ignores malformed records', () => {
    const storage = storageWith()
    writeSkillPins(storage, [' alpha ', 'alpha', '', 'beta'])
    expect(readSkillPins(storage)).toEqual(['alpha', 'beta'])
    expect(readSkillPins(storageWith('{"bad":true}'))).toEqual([])
    expect(readSkillPins(storageWith('not-json'))).toEqual([])
    expect(readSkillPins(storageWith(JSON.stringify(['ok', 3, null, '  ', 'ok'])))).toEqual(['ok'])
  })

  it('caps stored pins and lets storage errors surface to the caller', () => {
    const map = new Map<string, string>()
    const storage = {
      getItem: (key: string) => map.get(key) ?? null,
      setItem: (key: string, value: string) => { map.set(key, value) },
    }
    writeSkillPins(storage, Array.from({ length: 600 }, (_, index) => `skill-${index}`))
    expect(readSkillPins(storage)).toHaveLength(500)
    expect(() => writeSkillPins({ setItem: () => { throw new Error('full') } }, ['a'])).toThrow('full')
  })
})

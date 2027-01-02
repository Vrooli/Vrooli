import { expect, it } from 'vitest'
import { groupRosterByTeam, readStoredSeats, seatLabels, seatRoster, writeStoredSeats } from './seats'

it.each([0,1,5,6,50,500])('keeps the existing %i agents in place through reorder and growth', count => {
  const actors = Array.from({length: count}, (_, index) => ({id: String(index)}))
  const seats = seatRoster([], actors)
  expect(seats).toEqual(actors.map(actor => actor.id))
  expect(seatRoster(seats, [...actors].reverse())).toBe(seats)
  expect(seatRoster(seats, [{id: 'join'}, ...actors])).toEqual([...seats,'join'])
})
it('reuses vacancies and trims empty trailing districts without moving other agents', () => {
  const seats = ['a','b','c',null,null,'d']
  const next = seatRoster(seats, [{id:'c'},{id:'a'},{id:'e'}])
  expect(next).toEqual(['a','e','c'])
  expect(seats[1]).toBe('b')
})

it('distinguishes shared prefixes, keeps short names, and ignores empty seats', () => {
  expect(seatLabels(['Aquila Launch Coordinator', 'Aquila Product Coordinator', '', 'Pip', 'Bug Investigator']))
    .toEqual(['Launch', 'Product', '', 'Pip', 'Bug'])
})

it('keeps non-Latin names and uses initials for long multiword roles', () => {
  expect(seatLabels(['星', 'Infrastructure Orchestration', 'browser-automation']))
    .toEqual(['星', 'IO', 'browser'])
})

it('persists seat placement across reloads and safely handles unavailable storage', () => {
  const values = new Map<string, string>()
  const storage = {
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => { values.set(key, value) },
  }
  writeStoredSeats(storage, ['a', null, 'b', null, null])
  expect(readStoredSeats(storage)).toEqual(['a', null, 'b'])
  // Malformed or oversized placement never breaks startup.
  values.set('world-seats-v1', '{not json')
  expect(readStoredSeats(storage)).toEqual([])
  values.set('world-seats-v1', JSON.stringify([1, { bad: true }, 'x']))
  expect(readStoredSeats(storage)).toEqual([null, null, 'x'])
  const broken = { getItem: () => { throw new Error('blocked') }, setItem: () => { throw new Error('blocked') } }
  expect(readStoredSeats(broken)).toEqual([])
  expect(() => writeStoredSeats(broken, ['a'])).not.toThrow()
})

it('groups a team roster before first seating and seats joiners with their team', () => {
  const roster = [{ id: 'a1' }, { id: 'b1' }, { id: 'a2' }, { id: 'b2' }, { id: 'solo' }]
  const teams = [
    { id: 'a', memberIds: ['a1', 'a2'] },
    { id: 'b', memberIds: ['b1', 'b2'] },
  ]
  expect(groupRosterByTeam(roster, teams).map(actor => actor.id)).toEqual(['a1', 'a2', 'b1', 'b2', 'solo'])
  const seats = seatRoster([], groupRosterByTeam(roster, teams), id => teams.find(team => team.memberIds.includes(id))?.id)
  expect(seats).toEqual(['a1', 'a2', 'b1', 'b2', 'solo'])
  expect(seatRoster(['a1', 'b1', 'b2', null, null], [{ id: 'a1' }, { id: 'b1' }, { id: 'b2' }, { id: 'a2' }],
    id => id.startsWith('a') ? 'a' : 'b')).toEqual(['a1', 'b1', 'b2', 'a2'])
})

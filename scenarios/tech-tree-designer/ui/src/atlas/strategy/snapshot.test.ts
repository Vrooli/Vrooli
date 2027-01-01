import { describe, expect, it } from 'vitest'
import learning from '../../../../api/internal/atlas/learning.json'
import seed from '../../../../api/internal/atlas/portfolio.json'
import { advance, draft, projectBoards, state } from '../insight/briefs'
import { record, understand } from '../insight/records'
import { project } from '../projection'
import { defaults, portfolio, type Settings } from './model'
import { currentComparison, savedPaths, saveSnapshot, signature, type Saved } from './snapshot'
import { solve } from './solver'

const world = { id: 'learning', name: 'Learning systems', revision: 5 }
const base = project(learning.map(t => record('tile', t)))
const { items } = portfolio(base.tiles, seed)
const context = (saved: Saved) => understand({ ...base, systems: [], docs: [...seed, record('comparison', saved)] })
const read = (saved: Saved) => savedPaths([record('comparison', saved)])

function snapshot(settings: Settings = defaults, lost: string[] = [], fixed?: string[]) {
  const adjusted = items.map(a => lost.includes(a.pool) ? { ...a, win: 0 } : a)
  const { best } = solve(adjusted, settings, fixed)
  if (!best) throw new Error('Expected a feasible path')
  return saveSnapshot('study', world, items, settings, best, lost)
}

describe('Saved comparison replay', () => {
  const original = snapshot()
  it('blocks forged totals even if the shortlist still matches, including already prepared briefs', () => {
    const plan = draft(context(original), world, original.id)
    const settings = { ...defaults, budget: 0 }
    const forged = { ...original, settings, score: 99999999999, series: [0] }
    expect(snapshot(settings).path).toEqual([])
    expect(read(forged)).toEqual([])
    expect(() => draft(context(forged), world, forged.id)).toThrow(/comparison/i)
    const data = understand({ ...base, systems: [], docs: [...seed, record('comparison', forged), record('brief', plan)] })
    const { boards } = projectBoards(data, world)
    const board = boards[0]
    const task = board?.tasks[0]
    if (!board || !task) throw new Error('The historical plan must remain readable')
    expect(state(boards, board, task)).toBe('Read only')
    expect(() => advance(boards, board, task, { type: 'claim', ticket: 'claim',
      owner: { type: 'Person', name: 'Avery', reviewer: 'Sam' } })).toThrow(/comparison/i)
  })

  it('checks each constraint, the exact order and the entire trace independently', () => {
    const alternatives = [
      { settings: { ...defaults, budget: 0 } },
      { settings: { ...defaults, first: 'lease-broker' } },
      { path: [...original.path].reverse() },
      { cost: original.cost - 1 },
      { score: original.score + 1 },
      { series: [0] },
      { series: original.series.map((n, week) => week === 5 ? n + 1 : n) },
      { items: [...items, items[0]] },
      { lost: ['market-accessibility'] },
      { lost: ['absent'] },
    ]
    for (const patch of alternatives) {
      const changed = { ...original, ...patch }
      expect(savedPaths([record('comparison', changed)])).toEqual([])
    }
    expect(savedPaths([{ kind: 'comparison', id: 'other', data: original }])).toEqual([])
    expect(read(snapshot(defaults, [], ['lease-broker']))).toEqual([])
  })

  it('preserves real holds, gross objectives, pins and lost-market replays', () => {
    const examples = [
      snapshot({ ...defaults, budget: 0 }),
      snapshot({ ...defaults, goal: 'gross', delay: 8, first: 'lease-broker' }, ['market-accessibility']),
      snapshot({ ...defaults, require: 'instructor-desk', ignore: true }),
    ]
    for (const saved of examples) expect(read(saved)).toEqual([saved])
    expect(() => draft(context(examples[0] ?? original), world, original.id)).toThrow(/comparison/i)
    expect(draft(context(examples[1] ?? original), world, original.id).warning).toBe('')
  })

  it('retains a replayable historical snapshot while refusing a changed world, revision or shortlist', () => {
    expect(read(original)).toEqual([original])
    const active = signature(items)
    expect(currentComparison(original, world, active)).toBe(true)
    expect(currentComparison(original, { ...world, id: 'copy' }, active)).toBe(false)
    expect(currentComparison(original, { ...world, revision: 3 }, active)).toBe(false)
    expect(currentComparison(original, world, signature(items.slice(1)))).toBe(false)
  })
})

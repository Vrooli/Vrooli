import { describe, expect, it } from 'vitest'
import learning from '../../../../api/internal/atlas/learning.json'
import seed from '../../../../api/internal/atlas/portfolio.json'
import receipt from '../../../../formal/receipt.json'
import { project } from '../projection'
import type { Document } from '../model'
import {
  defaults, isMarket, isRelease, money, portfolio, requirements, settingsFor, strategyMeasures, type Offer, type Settings,
} from './model'
import { capture, savedPaths, signature } from './snapshot'
import { commitments, compare, evaluate, rank, rate, solve, stressCases, trace } from './solver'

const { tiles } = project(learning.map(data => ({ kind: 'tile', id: data.id, data })))
const book = portfolio(tiles, seed)
const { items } = book
const risks = ['market-equipment', 'market-collaboration', 'market-accessibility']
const base: Offer = {
  id: 'solo', name: 'Solo', pool: 'buyers', market: 'Buyers', weeks: 3, cost: 200, tam: 5200, paid: 0,
  pressure: 0, win: 100, reach: 100, margin: 50, deps: [], providers: [], note: '',
}

describe('Shared budgets and proposed work', () => {
  it('conserves distinct budgets at every scope while retaining missing and zero separately', () => {
    expect(book.errors).toEqual([])
    expect(book.summary('')).toMatchObject({
      tam: 53600000, known: 10, revenue: 54000, covered: 21550000, paid: null,
      earn: 1327428, linked: 100, uncertain: true,
    })
    expect(book.summary('seat-handoff')).toMatchObject({ tam: 1600000, paid: .25, revenue: 4000, time: 19 })
    expect(book.summary('bench-diagnostics').paid).toBe(0)
    expect(book.summary('reference-checks').paid).toBeNull()
    const measure = strategyMeasures(tiles, seed)
    expect(measure('turn-queue', 'earn')?.value).toBe(134064)
    expect(measure('', 'earn')?.label).toBe('$1.3M*')
    expect(measure('', 'count')).toBeUndefined()
    expect(measure('unknown', 'paid')?.label).toBe('—')
    expect(measure('turn-queue', 'time')?.value).toBe(9)
  })

  it('retains attribution after moving, renaming and archiving a placement', () => {
    const moved = tiles.map(t => t.id === 'turn-queue' ? { ...t, name: 'Queue', parent: 'interactive-control' } : t)
    const updated = portfolio(moved, seed)
    expect(updated.summary('turn-queue')).toMatchObject({ tam: 1600000, revenue: 4000 })
    expect(updated.summary('')).toMatchObject({ tam: 53600000, revenue: 54000 })
    const archived = portfolio(moved.map(t => t.id === 'interactive-control' ? { ...t, archived: true } : t), seed)
    expect(archived.summary('turn-queue').tam).toBeNull()
    expect(archived.summary('instructor-desk').time).toBeNull()
    expect(solve(archived.items, { ...defaults, require: 'instructor-desk' }).best).toBeNull()
  })

  it('rejects malformed records, duplicate offers, overlarge sets and impossible settings', () => {
    expect(isRelease({ ...base, weeks: 0 })).toBe(false)
    expect(isMarket({ ...base, paid: 5201 })).toBe(false)
    expect(isMarket({ ...base, paid: null })).toBe(true)
    expect(isMarket({ ...base, tam: 1.5 })).toBe(false)
    expect(isRelease({ ...base, pressure: 101 })).toBe(false)
    expect(settingsFor([{ kind: 'preference', id: 'forecast', data: { ...defaults, horizon: -52 } }])).toEqual(defaults)
    expect(() => solve([base, base])).toThrow(RangeError)
    expect(() => solve(Array.from({ length: 13 }, (_, i) => ({ ...base, id: String(i) })))).toThrow(RangeError)
    expect(() => solve([base, { ...base, id: 'second', paid: 1 }])).toThrow(/Conflicting/)
    expect(() => solve([base], { ...defaults, horizon: 1e6 })).toThrow(RangeError)
  })

  it('requires explicit zero costs and blocks drafts whose build cost was never estimated', () => {
    const draft = { ...base, cost: 0, costUnknown: true }
    expect(isRelease(draft)).toBe(true)
    expect(isRelease({ ...draft, cost: 100 })).toBe(false)
    expect(() => solve([draft])).toThrow(/build cost/)
    expect(solve([{ ...draft, costUnknown: false }]).best?.ids).toEqual([base.id])
  })

  it('keeps incompatible years and missing references out of the total', () => {
    const changed = seed.map(d => d.kind === 'market' && d.id === 'market-equipment' ?
      { ...d, data: { ...d.data, period: 'Another year' } } : d)
    const mixed = portfolio(tiles, changed)
    expect(mixed.summary('').tam).toBeNull()
    expect(mixed.summary('').earn).toBeNull()
    expect(mixed.errors).toHaveLength(1)
    const missing = portfolio(tiles, seed.filter(d => d.id !== 'market-equipment'))
    expect(missing.summary('lease-broker').tam).toBeNull()
    expect(missing.errors).toHaveLength(1)
  })

  it('isolates unresolved, circular and shared prerequisites', () => {
    const delivery = requirements(['instructor-desk'], book.offers)
    expect([...delivery.jobs.keys()]).toEqual(['lease-broker', 'turn-queue', 'handoff-log', 'instructor-desk'])
    expect(delivery).toMatchObject({ weeks: 19, cost: 45000, cycle: false })
    expect(requirements(['unknown'], book.offers).missing.has('unknown')).toBe(true)
    const cycle = { ...base, deps: [base.id] }
    expect(requirements([base.id], new Map([[base.id, cycle]])).cycle).toBe(true)
    expect(solve([cycle], { ...defaults, require: base.id }).best).toBeNull()
  })
})

describe('Release paths in integer cents', () => {
  it('reproduces the checked study and independently traces every launch', () => {
    const result = compare(items, defaults)
    expect(result.states).toBe(75)
    expect(result.edges).toBe(177)
    expect(result.best).toMatchObject({ cost: 63000, finish: 24, score: 30544789, ids: receipt.bound.path })
    expect(result.series[52]).toBe(receipt.bound.optimumCents)
    expect(result.other?.score).toBe(30058305)
    expect(result.other?.ids[0]).toBe('pair-notebook')
    expect(result.forecasts.map(f => f.path?.steps[0]?.id)).toEqual(Array(4).fill('live-caption-desk'))
    const same = solve(items, { ...defaults, ignore: true }, result.best?.ids).best
    const replan = solve(items, { ...defaults, ignore: true }).best
    expect(same?.score).toBe(15169834)
    expect(replan?.score).toBe(23713419)
    expect(replan?.ids).toContain('turn-queue')
    expect(solve(items, { ...defaults, horizon: 26 }).best?.ids).toContain('handoff-log')
    expect(solve(items, { ...defaults, delay: 17, curve: 3 }).best?.ids).toEqual(['lease-broker', 'bench-diagnostics', 'reference-checks'])
  })

  it('attributes only shared-market improvements and detects schedule tampering', () => {
    const path = ['lease-broker', 'turn-queue', 'handoff-log', 'instructor-desk']
    const result = solve(items, defaults, path).best
    if (!result) throw Error('Expected a feasible example')
    expect(result.score).toBe(9845279)
    expect(result.steps[3]?.gain).toBe(-931631)
    expect(result.steps.map(s => s.finish)).toEqual([4, 9, 12, 19])
    expect(result.steps.slice(1).map(s => rate(s, 19, defaults))).toEqual([149065, 262276, 278708])
    expect(solve(items, defaults, path.filter(k => k !== 'handoff-log')).best).toBeNull()
    expect(solve(items, defaults, [...path, 'lease-broker']).best).toBeNull()
    expect(() => trace({ ...result, score: result.score + 1 }, defaults)).toThrow(/trace/)
  })

  it('breaks score ties by cost and finish, prefers holding to a loss, and keeps negative mandatory scores', () => {
    const loss = { ...base, win: 0 }
    const free = compare([loss], defaults)
    expect(free.best?.ids).toEqual([])
    expect(free.other?.score).toBe(-20000)
    expect(solve([loss], { ...defaults, require: loss.id }).best?.score).toBe(-20000)
    expect(solve([{ ...loss, cost: 0 }]).best?.ids).toEqual([])
    const blocked = compare([base], { ...defaults, require: base.id, budget: 199 })
    expect(blocked.best).toBeNull()
    expect(blocked.other?.ids).toEqual([])
    expect(solve([base], { ...defaults, first: 'gone' }).best).toBeNull()
    expect(solve([base], { ...defaults, delay: 20, horizon: 13 }).best?.ids).toEqual([])
  })

  it('keeps whole-cent ties at the $1T bound and avoids sub-cent display errors', () => {
    const half = { ...base, tam: 999999780000, reach: 99, win: 99, margin: 99 }
    const numerator = BigInt(half.tam) * 99n ** 3n
    expect(numerator % 520000n).toBe(260000n)
    expect(rate(half, 0, defaults)).toBe(Number((numerator + 260000n) / 520000n))
    expect(money(-.003)).toBe('>−$0.01')
    expect(money(.01)).toBe('$0.01')
  })

  it('compares the DP with exhaustive serial execution on overlapping pools', () => {
    const offers = [base, { ...base, id: 'twin', weeks: 1, cost: 800, margin: 90 },
      { ...base, id: 'third', pool: 'other', deps: ['solo'], weeks: 2, cost: 100, tam: 15600 },
      { ...base, id: 'last', pool: 'other', tam: 15600, weeks: 2, cost: 120, margin: 70, deps: ['third'] }]
    function brute(s: Settings) {
      let best: number | undefined
      function run(done: Map<string, number>, time: number, spent: number) {
        if ((!s.require || done.has(s.require)) && (!s.first || done.size)) {
          let score = s.goal === 'net' ? -spent * 100 : 0
          for (let w = 0; w < s.horizon; w++) {
            const pools = new Map<string, number>()
            for (const o of offers) {
              if ((done.get(o.id) ?? Infinity) > w) continue
              const cents = Math.round(o.tam * (s.goal === 'net' ? o.margin : 100) / 52)
              pools.set(o.pool, Math.max(cents, pools.get(o.pool) ?? 0))
            }
            for (const cents of pools.values()) score += cents
          }
          best = Math.max(score, best ?? -Infinity)
        }
        for (const o of offers) {
          if (done.has(o.id) || o.deps.some(id => !done.has(id))) continue
          if (!done.size && s.first && s.first !== o.id) continue
          if (o.cost + spent > s.budget || time + o.weeks > s.horizon) continue
          run(new Map(done).set(o.id, time + o.weeks), time + o.weeks, spent + o.cost)
        }
      }
      run(new Map(), s.delay, 0)
      return best
    }
    for (const budget of [250, 900, 2000]) for (const goal of ['net', 'gross'] as const)
      for (const first of ['', 'twin', 'solo']) for (const require of ['', 'last']) {
        const s = { ...defaults, budget, goal, first, require, horizon: 13, delay: 1 }
        expect(solve(offers, s).best?.score).toBe(brute(s))
      }
  })
})

describe('Uncertainty and replay', () => {
  it('recomputes first and longer commitments, counting tied best starts separately', () => {
    const jobs = stressCases(items, defaults, risks)
    const cases = jobs.map(j => evaluate(items, j))
    expect(cases.length).toBe(128)
    const rows = rank(items, cases)
    expect(rows[0]).toMatchObject({ id: 'lease-broker', worst: 1920832 })
    expect(rows[1]).toMatchObject({ id: 'live-caption-desk', worst: 2337506, ties: 64 })
    expect(rows.find(r => !r.id)?.worst).toBe(44079335)
    const run = commitments(items, cases)
    let next = run.next()
    while (!next.done) next = run.next()
    expect(next.value.limited).toBe(false)
    expect(next.value.rows.map(r => r.loss)).toEqual([1920832, 3102066, 3384977, 6414781, 11001149, 11894443, 12667819])
  })

  it('deduplicates lost markets and refuses a dollar rank for any blocked commitment', () => {
    expect(stressCases(items, defaults, ['market-calibration'])).toHaveLength(16)
    const blocked = stressCases([base], { ...defaults, budget: 1 }, [])
    const rows = rank([base], blocked.map(j => evaluate([base], j)))
    expect(rows[0]).toMatchObject({ id: '', ties: 8, worst: 0 })
    expect(rows[1]).toMatchObject({ id: base.id, blocked: 8, worst: null })
  })

  it('retains the original inputs and recognizes changed estimates after a round trip', () => {
    const best = solve(items, defaults).best
    if (!best) throw Error('Missing path')
    const entry = {
      ...capture({ id: 'w', name: 'World', revision: 7 }, items, defaults, best),
      id: 'p', at: '2026-12-31', name: 'Study',
    }
    const doc: Document = { kind: 'comparison', id: 'p', data: JSON.parse(JSON.stringify(entry)) }
    const saved = savedPaths([doc, { ...doc, data: { ...entry, path: [42] } }])
    expect(saved.length).toBe(1)
    expect(saved[0]?.series[52]).toBe(30544789)
    expect(signature(saved[0]?.items ?? [])).toBe(signature([...items].reverse()))
    expect(signature(items.map(a => ({ ...a, cost: a.cost + 1 })))).not.toBe(signature(items))
  })
})

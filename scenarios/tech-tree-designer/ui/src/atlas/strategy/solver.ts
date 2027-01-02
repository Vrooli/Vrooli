import { annualPotential, curves, defaults, isMarket, isRelease, isSettings } from './model.ts'
import type { Offer, Settings } from './model'

export interface Step extends Offer {
  begin: number
  finish: number
  /** Incremental revenue and change in objective in integer cents. */
  delta: number
  gain: number
}
export interface Path {
  steps: Step[]
  ids: string[]
  finish: number
  cost: number
  score: number
}
export interface Comparison {
  best: Path | null
  choices: Path[]
  states: number
  edges: number
  series: number[]
}

export function reserve(offer: Offer, week: number, settings: Settings) {
  const t = week / 52
  const force = settings.curve === 0 ? 0 : settings.curve === 1 ? t :
    settings.curve === 2 ? t + .8 * t * t : Math.expm1(Math.min(6, t + t*t))
  return Math.exp(-offer.pressure / 100 * force * settings.intensity / 100)
}

export function annual(offer: Offer, week: number, settings: Settings) {
  return !offer.pool || (settings.ignore && offer.paid === null) ? 0 :
    annualPotential(offer) * reserve(offer, week, settings)
}

/** USD × percentage points³ × 100 cents ÷ (52 weeks × 100³).
 * Split the quotient before multiplying to preserve half-cent ties up to $1T.
 * With decay, the floating-point scenario curve precedes cent rounding.
 */
export function rate(offer: Offer, week: number, settings: Settings) {
  if (!offer.pool || (settings.ignore && offer.paid === null)) return 0
  const base = offer.tam - (offer.paid ?? 0)
  const weight = offer.reach * offer.win * (settings.goal === 'gross' ? 100 : offer.margin)
  const share = reserve(offer, week, settings)
  if (share === 1) return Math.floor(base / 520000) * weight + Math.round((base % 520000) * weight / 520000)
  return Math.round(base * weight / 520000 * share)
}

const zero = (): Path => ({ steps: [], ids: [], finish: 0, cost: 0, score: 0 })
const order = (a: Path, b: Path) => b.score - a.score || a.cost - b.cost || a.finish - b.finish
const missingBit = 1 << 12

interface Transition {
  offer: Offer
  next: number
  begin: number
  finish: number
  delta: number
  gain: number
}

/** A completed subset fixes both elapsed time and consumed budget. Future
 * marginal revenue depends only on that subset and the calendar week.
 * The graph is acyclic because each edge sets exactly one new bit.
 */
function compile(items: Offer[], settings: Settings) {
  if (!isSettings(settings) || items.length > 12 || new Set(items.map(x => x.id)).size !== items.length)
    throw new RangeError('Use valid settings and up to 12 distinct releases.')
  const pools = new Map<string, Offer>()
  for (const offer of items) {
    if (!isRelease(offer) || !isMarket(offer)) throw new RangeError('Invalid offer.')
    if (offer.costUnknown) throw new RangeError('Enter a build cost for each release.')
    const other = pools.get(offer.pool)
    if (other && (offer.tam !== other.tam || offer.paid !== other.paid))
      throw new RangeError('Conflicting budget or receipts in a shared market.')
    pools.set(offer.pool, offer)
  }
  const { horizon, budget, goal } = settings
  const bit = (id: string) => {
    const i = items.findIndex(a => a.id === id)
    return i < 0 ? missingBit : 1 << i
  }
  const offers = items.map((offer, i) => ({
    offer, flag: 1 << i, required: offer.deps.reduce((m, id) => m | bit(id), 0),
    group: items.reduce((m, x, j) => x.pool === offer.pool ? m | (1 << j) : m, 0),
    rates: Array.from({ length: horizon }, (_, w) => rate(offer, w, settings)),
  }))
  const tails = new Map<number, Float64Array>()
  function remaining(mask: number, from: number) {
    if (!mask || from >= horizon) return 0
    let rates = tails.get(mask)
    if (!rates) {
      rates = new Float64Array(horizon)
      for (const item of offers) {
        if (!(mask & item.flag)) continue
        for (let w = 0; w < horizon; w++) rates[w] = Math.max(rates[w] ?? 0, item.rates[w] ?? 0)
      }
      for (let w = horizon - 2; w >= 0; w--) rates[w] = (rates[w] ?? 0) + (rates[w + 1] ?? 0)
      tails.set(mask, rates)
    }
    return rates[from] ?? 0
  }
  function moves(mask: number, begin: number, spent: number) {
    const edges: Transition[] = []
    for (const { offer, flag, required, group } of offers) {
      if (mask & flag || (mask & required) !== required) continue
      const finish = begin + offer.weeks
      if (finish > horizon || spent + offer.cost > budget) continue
      const next = mask | flag
      const delta = remaining(next & group, finish) - remaining(mask & group, finish)
      edges.push({ offer, begin, next, finish, delta, gain: delta - (goal === 'net' ? 100 * offer.cost : 0) })
    }
    return edges
  }
  return { moves, bit }
}

function materialize(arcs: Transition[]): Path {
  const path = zero()
  for (const { offer, begin, finish, delta, gain } of arcs) {
    path.steps.push({ ...offer, begin, finish, delta, gain })
    path.ids.push(offer.id)
    path.finish = finish
    path.cost += offer.cost
    path.score += gain
  }
  return path
}

/** Independent cash-flow trace. Pay when work starts, then accumulate
 * each week's best launched offer from each pool through week H−1. */
export function trace(path: Path, settings: Settings) {
  const series: number[] = []
  let balance = 0
  for (let t = 0; t <= settings.horizon; t++) {
    const earned = new Map<string, number>()
    for (const step of path.steps) {
      if (t === step.begin && settings.goal === 'net') balance -= step.cost * 100
      if (t >= step.finish && t < settings.horizon)
        earned.set(step.pool, Math.max(earned.get(step.pool) ?? 0, rate(step, t, settings)))
    }
    series.push(balance)
    for (const v of earned.values()) balance += v
  }
  if (balance !== path.score) throw Error('Weekly trace does not agree with the release sequence.')
  return series
}

interface Prefix {
  mask: number
  score: number
  time: number
  cost: number
  prev?: Prefix
  arc?: Transition
}
function unpack(prefix: Prefix) {
  const arcs: Transition[] = []
  for (let p: Prefix | undefined = prefix; p?.arc; p = p.prev) arcs.push(p.arc)
  return materialize(arcs.reverse())
}

/** Maximize score for each reachable completed set. An explicit sequence
 * fixes every move, including the decision to stop. */
export function solve(items: Offer[], settings: Settings = defaults, sequence?: string[]): Comparison {
  const { moves, bit } = compile(items, settings)
  const start: Prefix = { mask: 0, score: 0, time: settings.delay, cost: 0 }
  const dp: Prefix[] = [start]
  const allowed = settings.require ? bit(settings.require) : 0
  let states = 0
  let edges = 0
  const eligible: Prefix[] = []
  for (let mask = 0; mask < 1 << items.length; mask++) {
    const current = dp[mask]
    if (!current) continue
    states++
    if ((mask & allowed) === allowed && (!settings.first || mask) && (!sequence || sequence.length === edges))
      eligible.push(current)
    for (const arc of moves(mask, current.time, current.cost)) {
      if (!mask && settings.first && arc.offer.id !== settings.first) continue
      if (sequence && sequence[edges] !== arc.offer.id) continue
      edges++
      const previous = dp[arc.next]
      const score = current.score + arc.gain
      if (!previous || previous.score < score) dp[arc.next] = {
        mask: arc.next, score, cost: current.cost + arc.offer.cost, time: arc.finish, prev: current, arc,
      }
      if (sequence) break
    }
  }
  eligible.sort((a, b) => b.score - a.score || a.cost - b.cost || a.time - b.time)
  const choices = eligible.slice(0, 5).map(unpack)
  const best = choices[0] ?? null
  return { best, choices, states, edges, series: best ? trace(best, settings) : [] }
}

/** Free second decisions. One backward pass scores every first commitment,
 * including a full-horizon hold, without repeating the search for each one. */
function continuations(items: Offer[], settings: Settings) {
  const { moves } = compile(items, settings)
  const memo = new Map<number, Suffix>()
  function extend(arc: Transition, spent: number): Suffix {
    const next = best(arc.next, arc.finish, spent + arc.offer.cost)
    return {
      arc, next, score: arc.gain + next.score, cost: arc.offer.cost + next.cost, finish: next.finish,
    }
  }
  function best(mask: number, begin: number, spent: number): Suffix {
    const known = memo.get(mask)
    if (known) return known
    let winner: Suffix = { score: 0, cost: 0, finish: begin }
    for (const arc of moves(mask, begin, spent)) {
      const plan = extend(arc, spent)
      if (plan.score > winner.score || (plan.score === winner.score &&
        (plan.cost < winner.cost || (plan.cost === winner.cost && plan.finish < winner.finish)))) winner = plan
    }
    memo.set(mask, winner)
    return winner
  }
  return { moves, best, extend }
}
function starts(items: Offer[], settings: Settings) {
  const { moves, extend } = continuations(items, settings)
  const choices = new Map<string, Path>([['', zero()]])
  for (const arc of moves(0, settings.delay, 0)) {
    const arcs: Transition[] = []
    for (let p: Suffix | undefined = extend(arc, 0); p?.arc; p = p.next) arcs.push(p.arc)
    choices.set(arc.offer.id, materialize(arcs))
  }
  return choices
}

export function compare(items: Offer[], settings: Settings) {
  const result = solve(items, settings)
  const other = settings.first || settings.require
    ? solve(items, { ...settings, first: '', require: '' }).best
    : [...starts(items, settings).values()].filter(p => p.ids[0] !== result.best?.ids[0]).sort(order)[0]
  const forecasts = curves.map((name, curve) => ({
    name, curve, path: curve === settings.curve ? result.best : solve(items, { ...settings, curve }).best,
  }))
  return { ...result, other, forecasts, otherSeries: other ? trace(other, settings) : [] }
}

export interface StressCase { settings: Settings; lost: string[] }
export function stressCases(items: Offer[], settings: Settings, pools: string[]) {
  if (pools.length > 3) throw RangeError('Select up to three budgets.')
  const missing = new Set(items.filter(a => a.pool && a.paid === null).map(a => a.pool))
  const columns = new Map<string, { ignore: boolean; lost: string[] }>()
  for (const ignore of missing.size ? [false, true] : [false]) {
    for (let mask = 0; mask < 1 << pools.length; mask++) {
      const lost = pools.filter((k, j) => mask & (1 << j) && !(ignore && missing.has(k)))
      const key = JSON.stringify([...new Set(ignore ? [...missing, ...lost] : lost)].sort())
      if (!columns.has(key)) columns.set(key, { ignore, lost })
    }
  }
  const jobs: StressCase[] = []
  for (let curve = 0; curve < curves.length; curve++) {
    for (const delay of [0, 8]) for (const { ignore, lost } of columns.values())
      jobs.push({ settings: { ...settings, first: '', require: '', delay, curve, ignore }, lost })
  }
  return jobs
}
export function evaluate(items: Offer[], job: StressCase) {
  const adjusted = items.map(a => job.lost.includes(a.pool) ? { ...a, win: 0 } : a)
  const choices = starts(adjusted, job.settings)
  const winner = [...choices.values()].sort(order)[0] ?? zero()
  return { ...job, choices, winner }
}
export type TestedCase = ReturnType<typeof evaluate>

export function rank(items: Offer[], cases: TestedCase[]) {
  const options = items.filter(x => !x.deps.length).map(({ id, name }) => ({ id, name }))
  options.push({ id: '', name: 'Hold budget' })
  const ranked = options.map(({ id, name }) => {
    let worst = 0
    let blocked = 0
    let ties = 0
    let at = 0
    cases.forEach((job, i) => {
      const path = job.choices.get(id)
      if (!path) {
        if (!blocked) at = i
        blocked++
        return
      }
      const gap = job.winner.score - path.score
      if (gap === 0) ties++
      if (!blocked && gap > worst) { worst = gap; at = i }
    })
    return { id, name, blocked, ties, at, worst: blocked ? null : worst }
  }).sort((a, b) => a.blocked - b.blocked || (a.worst ?? 0) - (b.worst ?? 0) || Number(!!a.id) - Number(!!b.id))
  return ranked.map((row, index) => ({ ...row, index }))
}

interface Commitment {
  order: string[]
  parent: number
  mask: number
  weeks: number
  cost: number
  worstStop: number
  worstContinue: number
  current: number
}

/** The latest possible start identifies the prefixes feasible in all cases.
 * A shorter prefix is a commitment to stop. At the lock length the case
 * becomes known and an optimal continuation is available. Only report
 * complete depths when the number of permutations becomes large. */
export function* commitments(items: Offer[], cases: TestedCase[]) {
  const latest = cases.reduce<TestedCase | undefined>((a, b) => !a || b.settings.delay > a.settings.delay ? b : a, undefined)
  if (!latest) throw Error('Choose at least one stress case.')
  const { moves } = compile(items, latest.settings)
  const tree: Commitment[] = [{ parent: -1, mask: 0, cost: 0, weeks: 0, order: [], worstStop: 0, worstContinue: 0, current: 0 }]
  let first = 0
  let depth = 0
  let limited = false
  while (first < tree.length) {
    const end = tree.length
    for (let parent = first; parent < end; parent++) {
      const p = tree[parent]
      if (!p) continue
      for (const { offer, next } of moves(p.mask, latest.settings.delay + p.weeks, p.cost)) {
        tree.push({
          mask: next, parent, weeks: p.weeks + offer.weeks, cost: p.cost + offer.cost,
          order: [...p.order, offer.name], worstStop: 0, worstContinue: 0, current: 0,
        })
      }
      if (tree.length > 15000) { tree.length = end; limited = true; break }
    }
    if (tree.length === end) break
    first = end
    depth++
  }
  for (const job of cases) {
    const adjusted = items.map(a => job.lost.includes(a.pool) ? { ...a, win: 0 } : a)
    const graph = continuations(adjusted, job.settings)
    const gains = new Map<number, Map<number, number>>()
    for (const prefix of tree) {
      const parent = tree[prefix.parent]
      if (parent) {
        let table = gains.get(parent.mask)
        if (!table) {
          const choices = graph.moves(parent.mask, parent.weeks + job.settings.delay, parent.cost)
          table = new Map(choices.map(a => [a.next, a.gain]))
          gains.set(parent.mask, table)
        }
        const gain = table.get(prefix.mask)
        if (gain === undefined) throw Error('An expected common start is unavailable.')
        prefix.current = parent.current + gain
      }
      const gap = job.winner.score - prefix.current
      const rest = graph.best(prefix.mask, prefix.weeks + job.settings.delay, prefix.cost)
      prefix.worstStop = Math.max(prefix.worstStop, gap)
      prefix.worstContinue = Math.max(prefix.worstContinue, gap - rest.score)
    }
    yield
  }
  const rows = Array.from({ length: Math.max(1, depth) }, (_, i) => {
    const length = i + 1
    const options = tree.filter(p => p.order.length <= length)
      .map(p => ({ order: p.order, loss: p.order.length === length ? p.worstContinue : p.worstStop }))
      .sort((a, b) => a.loss - b.loss)
    const winner = options[0]
    if (!winner) throw Error('Missing hold option.')
    return { length, choices: options.length, ...winner, ties: options.filter(p => p.loss === winner.loss).length }
  })
  return { rows, limited }
}

interface Suffix {
  score: number
  cost: number
  finish: number
  next?: Suffix
  arc?: Transition
}

import type { Document, Measure, Metric, Tile } from '../model'

/** A budget can span many placements. An empty pool denotes an unpriced release. */
export interface Market {
  id: string
  name: string
  tam: number
  paid: number | null
  period?: string
  note?: string
}
export interface Release {
  id: string
  deps: string[]
  providers: string[]
  weeks: number
  cost: number
  /** New sketches reserve no estimate until a person enters the build cost, including zero. */
  costUnknown?: boolean
  reach: number
  win: number
  margin: number
  pressure: number
  pool: string
  note: string
}
export interface Offer extends Release {
  name: string
  market: string
  tam: number
  paid: number | null
  period?: string
  source?: string
}
export interface Settings {
  goal: 'net' | 'gross'
  budget: number
  horizon: number
  delay: number
  intensity: number
  curve: number
  first: string
  require: string
  ignore: boolean
}
export const defaults: Settings = {
  goal: 'net', budget: 63000, horizon: 52, delay: 0, intensity: 95,
  curve: 2, first: '', require: '', ignore: false,
}
export const curves = ['Frozen', 'Linear', 'Accelerating', 'Fast takeoff']
export const horizons = [13, 26, 52, 104]
export const record = (v: unknown): v is Record<string, unknown> =>
  typeof v === 'object' && v !== null && !Array.isArray(v)
export const strings = (v: unknown): v is string[] =>
  Array.isArray(v) && v.every(s => typeof s === 'string')
const integer = (v: unknown, hi: number, lo = 0): v is number =>
  typeof v === 'number' && Number.isInteger(v) && v >= lo && v <= hi

export function isRelease(v: unknown): v is Release {
  return record(v) && typeof v.id === 'string' && !!v.id &&
    strings(v.deps) && strings(v.providers) && integer(v.weeks, 52, 1) && integer(v.cost, 1e8) &&
    (v.costUnknown === undefined || v.costUnknown === false || (v.costUnknown === true && v.cost === 0)) &&
    integer(v.reach, 100) && integer(v.win, 100) && integer(v.margin, 100) &&
    integer(v.pressure, 100) && typeof v.pool === 'string' && typeof v.note === 'string'
}
export function isMarket(v: unknown): v is Market {
  return record(v) && typeof v.id === 'string' && !!v.id && typeof v.name === 'string' &&
    !!v.name.trim() && integer(v.tam, 1e12) && (v.paid === null || integer(v.paid, v.tam)) &&
    (v.period === undefined || typeof v.period === 'string') &&
    (v.note === undefined || typeof v.note === 'string')
}
export function isSettings(v: unknown): v is Settings {
  return record(v) && (v.goal === 'net' || v.goal === 'gross') && integer(v.budget, 1e9) &&
    typeof v.horizon === 'number' && horizons.includes(v.horizon) && integer(v.delay, 26) &&
    integer(v.intensity, 200) && integer(v.curve, curves.length - 1) &&
    typeof v.first === 'string' && typeof v.require === 'string' && typeof v.ignore === 'boolean'
}
export function settingsFor(docs: Document[]): Settings {
  const data = docs.find(d => d.kind === 'preference' && d.id === 'forecast')?.data
  return isSettings(data) ? data : defaults
}

const compact = new Intl.NumberFormat('en-US', { notation: 'compact', maximumFractionDigits: 1 })
const whole = new Intl.NumberFormat('en-US', { maximumFractionDigits: 0 })
const currency = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD' })
export const exact = (v: number) => currency.format(v)
export function money(v?: number | null, full = false) {
  if (v == null) return '—'
  const n = Math.abs(v)
  if (n > 0 && n < .01) return v < 0 ? '>−$0.01' : '<$0.01'
  if (n > 0 && n < 1) return exact(v)
  return (v < 0 ? '−$' : '$') + (full ? whole : compact).format(n)
}
export function percent(x?: number | null) {
  if (x == null) return '—'
  return (x > 0 && x < .01 ? '<0.01' : x < 100 && x > 99.99 ? '>99.99' : String(+x.toFixed(2))) + '%'
}

export const definitions = {
  tam: ['Market size', 'Total addressable market · USD / year', 'Count each linked spending budget once. Branches can overlap. Only combine distinct budgets for the same period.'],
  earn: ['Sales potential', 'Additional sales · USD / year', 'Assume immediate launch. Multiply remaining spending by reach and share of reach. Use only the strongest offer per budget. Compare paths to include timing and build costs.'],
  paid: ['Paid share', 'Budget receipts ÷ market size', 'Divide attributed receipts by total spending once across all linked budgets. A missing reading or a zero total leaves the share unknown. Receipts belong to budgets, with no allocation to individual apps.'],
  pressure: ['Substitution', 'Sales exposed to alternatives', 'Highest exposure among shortlisted offers. This judgment about price competition, free options and automation determines how fast the opportunity fades.'],
  time: ['Build effort', 'Weeks · one crew', 'Include all shortlisted prerequisites once, even outside this branch. Providers are assumed available.'],
} as const
export type ValueMetric = keyof typeof definitions
export const valueMetric = (key: Metric): key is ValueMetric => Object.prototype.hasOwnProperty.call(definitions, key)

export function annualPotential(a: Pick<Offer, 'tam' | 'paid' | 'reach' | 'win'>) {
  return (a.tam - (a.paid ?? 0)) * a.reach * a.win / 10000
}

interface Scope {
  markets: Set<Market>
  linked: number
  offers: Offer[]
  incomplete: boolean
}
const empty = (): Scope => ({ markets: new Set(), linked: 0, offers: [], incomplete: false })

/** Match by stable ID before walking the current tree. Moving an app cannot reassign its receipts. */
export function portfolio(tiles: Tile[], docs: Document[]) {
  const byId = new Map(tiles.map(t => [t.id, t]))
  const markets = new Map<string, Market>()
  const binding = new Map<string, string>()
  const offers = new Map<string, Offer>()
  const scopes = new Map<string, Scope>()
  const errors: string[] = []
  for (const { kind, id, data } of docs) {
    if (kind === 'market' && isMarket(data)) markets.set(id, data)
    if (kind === 'market-link' && record(data) && typeof data.pool === 'string') binding.set(id, data.pool)
  }
  // Propagation follows visible placement, independently of the dependency graph.
  function ancestors(id: string) {
    const seen = new Set<string>()
    let cursor = id
    while (cursor) {
      const tile = byId.get(cursor)
      if (!tile || tile.archived || seen.has(cursor)) return []
      seen.add(cursor)
      cursor = tile.parent
    }
    return [...seen, '']
  }
  function at(id: string) {
    const scope = scopes.get(id) ?? empty()
    scopes.set(id, scope)
    return scope
  }
  for (const { kind, id, data } of docs) {
    if (kind !== 'release') continue
    const tile = byId.get(id)
    if (tile?.kind !== 'app') continue
    const parents = ancestors(id)
    if (!parents.length) continue
    if (!isRelease(data)) {
      errors.push('Invalid release assumptions for ' + tile.name)
      parents.forEach(p => { at(p).incomplete = true })
      continue
    }
    if (data.costUnknown) errors.push('Enter a build cost for ' + tile.name + ' in Shortlist. Use $0 only for a free build.')
    const market = markets.get(data.pool)
    binding.set(id, data.pool)
    if (data.pool && !market) errors.push('Missing budget for ' + tile.name)
    const offer = {
      ...data, name: tile.name, market: market?.name ?? '', tam: market?.tam ?? 0,
      paid: market?.paid ?? null, period: market?.period, source: market?.note,
    }
    offers.set(id, offer)
    parents.forEach(p => at(p).offers.push(offer))
  }
  for (const [id, pool] of binding) {
    if (!pool || byId.get(id)?.kind !== 'app') continue
    const market = markets.get(pool)
    for (const p of ancestors(id)) {
      const scope = at(p)
      if (market) {
        scope.markets.add(market)
        scope.linked++
      } else scope.incomplete = true
    }
  }
  const summaries = new Map<string, Summary>()
  function summary(id: string) {
    const previous = summaries.get(id)
    if (previous) return previous
    const value = summarize(scopes.get(id) ?? empty(), offers)
    summaries.set(id, value)
    return value
  }
  const items = [...offers.values()]
  if (items.length > 12) errors.push('Reduce the shortlist to 12 active applications.')
  if (mixedPeriods(items.filter(a => a.pool))) errors.push('Align the annual periods for the shortlisted budgets.')
  return { markets, binding, items, offers, byId, scopes, summary, errors }
}
export type Portfolio = ReturnType<typeof portfolio>
function mixedPeriods(entries: { period?: string }[]) {
  return new Set(entries.map(x => x.period?.toLowerCase().trim()).filter(Boolean)).size > 1
}
export function requirements<T extends Release>(selected: string[], offers: Map<string, T>) {
  const jobs = new Map<string, T>()
  const pending = new Set<string>()
  const missing = new Set<string>()
  let cycle = false
  function include(id: string) {
    if (pending.has(id)) { cycle = true; return }
    if (jobs.has(id)) return
    const job = offers.get(id)
    if (!job) { missing.add(id); return }
    pending.add(id)
    job.deps.forEach(include)
    pending.delete(id)
    jobs.set(id, job)
  }
  selected.filter(Boolean).forEach(include)
  const all = [...jobs.values()]
  const weeks = all.reduce((n, job) => n + job.weeks, 0)
  const cost = all.reduce((n, job) => n + job.cost, 0)
  return { jobs, missing, cycle, weeks, cost }
}

function summarize(scope: Scope, offers: Map<string, Offer>) {
  const markets = [...scope.markets]
  const periods = mixedPeriods(markets)
  const sum = markets.reduce((v, m) => v + m.tam, 0)
  const valid = markets.length && !scope.incomplete && !periods && Number.isSafeInteger(sum)
  const tam = valid ? sum : null
  const reported = markets.filter(m => m.paid !== null)
  const known = reported.length
  const revenue = known ? reported.reduce((v, m) => v + (m.paid ?? 0), 0) : null
  const covered = reported.reduce((v, m) => v + m.tam, 0)
  const paid = tam && known === markets.length && revenue !== null ? revenue / tam * 100 : null
  const { jobs, missing, cycle, weeks } = requirements(scope.offers.map(r => r.id), offers)
  const time = jobs.size && !cycle && !missing.size && !scope.incomplete ? weeks : null
  const priced = scope.offers.filter(a => a.pool)
  const pressure = priced.length ? Math.max(...priced.map(a => a.pressure)) : null
  const top = new Map<string, number>()
  for (const a of priced) top.set(a.pool, Math.max(top.get(a.pool) ?? 0, annualPotential(a)))
  const sales = (list: Market[]) => top.size && valid ? list.reduce((n, m) => n + (top.get(m.id) ?? 0), 0) : null
  const earn = sales(markets)
  const floor = sales(reported)
  const uncertain = earn !== floor
  return { ...scope, markets, tam, known, revenue, covered, paid, missing, cycle, time, pressure, earn, top, floor, uncertain, periods }
}
export type Summary = ReturnType<typeof summarize>

export function reading(s: Summary, metric: ValueMetric): Measure {
  const value = s[metric]
  const pool = s.markets.length === 1 ? s.markets[0]?.name : ''
  const coverage = pool || (s.markets.length ? `${s.markets.length} budgets` : 'No linked budget')
  const issue = s.incomplete ? 'Missing release or budget' : s.periods ? 'Mixed budget periods' : ''
  if (metric === 'time') return {
    value, label: value == null ? '—' : `${value} wk`,
    detail: s.cycle ? 'Circular requirements' : s.missing.size ? 'Missing prerequisite' : `${s.offers.length} shortlisted`,
  }
  if (metric === 'pressure') return { value, label: percent(value), detail: s.top.size ? 'Highest exposure' : 'No priced offer' }
  if (metric === 'paid') return {
    value, label: percent(value), detail: issue || (s.markets.length ? `${s.known} of ${s.markets.length} budgets reported` : coverage),
  }
  if (metric === 'earn') return {
    value, label: money(value) + (s.uncertain ? '*' : ''),
    detail: issue || (s.top.size ? (pool || `${s.top.size} priced budgets`) + (s.uncertain ? ' · * Missing receipts assumed $0' : '') : 'No priced offer'),
  }
  return { value, label: money(value), detail: issue || (s.linked ? `${coverage} · ${s.linked}` + (s.linked === 1 ? ' app' : ' apps') + (s.linked > s.markets.length ? ' · counted once' : '') : coverage) }
}

export function strategyMeasures(tiles: Tile[], docs: Document[]) {
  const data = portfolio(tiles, docs)
  const unlinked = summarize(empty(), data.offers)
  return (id: string, metric: Metric): Measure | undefined =>
    valueMetric(metric) ? reading(data.scopes.has(id) ? data.summary(id) : unlinked, metric) : undefined
}

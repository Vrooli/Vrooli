import type { Document, World } from '../model'
import { isMarket, isRelease, isSettings, record, strings, type Offer, type Settings } from './model.ts'
import { solve, trace, type Path } from './solver.ts'

export function capture(world: World, items: Offer[], settings: Settings, path: Path, lost: string[] = []) {
  return {
    schema: 'atlas.path/1', world: world.id, revision: world.revision, worldName: world.name,
    basis: 'Conditional USD, 52 weeks per year. Score and weekly series in cents. Build cost in dollars.',
    settings, items, lost, path: path.ids, cost: path.cost, score: path.score, series: trace(path, settings),
  }
}
export type Snapshot = ReturnType<typeof capture>
export type Saved = Snapshot & { id: string; name: string; at: string }

export function saveSnapshot(id: string, world: World, items: Offer[], settings: Settings, path: Path, lost: string[]): Saved {
  return {
    ...capture(world, items, settings, path, lost), id, at: new Date().toISOString(),
    name: (path.steps[0]?.name ?? 'Hold budget') + ` · ${settings.horizon} weeks`,
  }
}

function offer(v: unknown): v is Offer {
  return record(v) && typeof v.market === 'string' && isMarket(v) && isRelease(v) && !v.costUnknown
}
function valid(v: unknown): v is Saved {
  return record(v) && v.schema === 'atlas.path/1' && typeof v.id === 'string' && !!v.id &&
    typeof v.name === 'string' && typeof v.at === 'string' && Number.isFinite(Date.parse(v.at)) &&
    typeof v.world === 'string' && !!v.world && typeof v.revision === 'number' && Number.isSafeInteger(v.revision) &&
    v.revision > 0 && typeof v.worldName === 'string' && typeof v.basis === 'string' && isSettings(v.settings) &&
    Number.isSafeInteger(v.cost) && Number.isSafeInteger(v.score) && Array.isArray(v.series) &&
    v.series.length === v.settings.horizon + 1 && v.series.every(Number.isSafeInteger) &&
    Array.isArray(v.items) && v.items.length > 0 && v.items.length <= 12 && v.items.every(offer) &&
    strings(v.path) && v.path.length <= v.items.length && strings(v.lost) &&
    v.lost.length <= v.items.length && new Set(v.lost).size === v.lost.length
}

/** Replay the recorded order on its own estimates before comparing them with
 * today's world. Another order tied for the same score is equally valid. */
function verified(entry: Saved) {
  const { items, lost, settings, path, cost, score, series } = entry
  const pools = new Set(items.map(a => a.pool).filter(Boolean))
  if (lost.some(id => !pools.has(id))) return false
  const adjusted = items.map(a => lost.includes(a.pool) ? { ...a, win: 0 } : a)
  try {
    const result = solve(adjusted, settings, path)
    return result.best?.cost === cost && result.best.score === score &&
      result.series.every((amount, week) => amount === series[week]) &&
      solve(adjusted, settings).best?.score === score
  } catch {
    // An imported graph can contain duplicate offers or inconsistent shared budgets.
    return false
  }
}

export function savedPaths(docs: Document[]) {
  return docs.flatMap(d => d.kind === 'comparison' && valid(d.data) && d.data.id === d.id && verified(d.data) ? [d.data] : [])
    .sort((a, b) => b.at.localeCompare(a.at))
}

export function currentComparison(entry: Saved, world: World, active: string) {
  return entry.world === world.id && entry.revision <= world.revision && signature(entry.items) === active
}

/** Wire object key order and server paging order have no bearing on the input set. */
export function signature(items: Offer[]) {
  return JSON.stringify(items.map(a => [
    a.id, a.name, [...a.deps].sort(), [...a.providers].sort(), a.weeks, a.cost, a.reach, a.win, a.margin,
    a.pressure, a.pool, a.note, a.market, a.tam, a.paid, a.period, a.source, !!a.costUnknown,
  ]).sort((a, b) => String(a[0]).localeCompare(String(b[0]))))
}
export const routeName = (path: Path) => path.steps.map(x => x.name).join(' → ') || 'Hold budget'
export const missing = (item: Offer) => !!item.pool && item.paid === null
export const objective = (settings: Settings) => settings.goal === 'net' ? 'Contribution after build' : 'Sales before costs'

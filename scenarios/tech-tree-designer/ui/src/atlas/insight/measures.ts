import type { Measure, Metric } from '../model'
import { isContract } from '../systems/evidence'
import { run } from '../systems/simulation'
import { challenged, settled, understand, type Snapshot, type Thread, type ContextIndex } from './records'

export const insightLabels = {
  gaps: 'Knowledge gaps', contradictions: 'Contradictions', stale: 'Staleness',
  importance: 'Strategic importance', uncertainty: 'Uncertainty', research: 'Research value',
  formal: 'Formalization coverage',
} as const
export type InsightMeasure = keyof typeof insightLabels
export const metrics = Object.keys(insightLabels).filter((s): s is InsightMeasure => Object.hasOwnProperty.call(insightLabels,s))

/** A mention of a system can apply to several accepted app mappings. Count each thought
 * at most once per ancestor, even if the author linked both a parent and a child. */
export function affected(index: ContextIndex, thread: Thread) {
  const ids = new Set(thread.belief.targets)
  const systems = new Set(thread.belief.systems)
  if (systems.size) for (const link of index.snapshot.links) {
    if (link.status === 'accepted' && systems.has(link.system)) ids.add(link.target)
  }
  return ids
}

function summary() {
  return { observed: 0, formal: 0, importance: 0, uncertainty: 0, contradictions: 0, stale: 0, research: 0, count: 0 }
}
type Reading = ReturnType<typeof summary>
const missing = (detail: string): Measure => ({ value: null, label: '—', detail })
function reading(metric: Metric, s: Reading, total: number): Measure {
  const raw = (value: number, detail: string) => ({value, label:value.toLocaleString(), detail})
  switch(metric) {
    case 'gaps': return total ? raw(total-s.observed, 'Apps without current evidence or an accepted mapping') : missing('No apps in this area')
    case 'contradictions': return raw(s.contradictions, 'Thoughts with a current challenge')
    case 'stale': return raw(s.stale, 'Thoughts with expired evidence or a decision due for review')
    case 'importance': return s.importance ? {value:s.importance, label:String(s.importance)+'/5', detail:'Highest assigned priority'} : missing('No priority has been assigned')
    case 'uncertainty': return s.count ? raw(s.uncertainty,'Open thoughts and decisions due for review') : missing('No thoughts recorded')
    case 'research': return s.importance ? raw(s.research, 'Sum of priorities on unsettled thoughts · unscored thoughts omitted') : missing('Assign a priority to estimate research value')
    case 'formal': {
      if (!total) return missing('No apps in this area')
      const value = 100*s.formal/total
      return {value, label:String(Number(value.toFixed(1)))+'%', detail:String(s.formal)+' of '+String(total)+' apps with an executable contract model · no implementation guarantee'}
    }
    default: return missing('Choose an understanding measure')
  }
}

/** Sparse over the existing hierarchy. A 200,000 app map with a few decisions
 * needs summaries only for the areas with actual observations. */
export function buildInsightMeasures(snapshot: Snapshot, today?: string) {
  const { index, threads } = understand(snapshot,today)
  const { tree } = index
  const scopes = new Map<string, Reading>()
  const none = summary()
  function scope(id: string) {
    const existing = scopes.get(id)
    if (existing) return existing
    const stats = summary()
    scopes.set(id, stats)
    return stats
  }
  const ancestors = (id: string) => tree.has(id) ? ['', ...tree.path(id).map(t => t.id)] : []
  const observed = new Set<string>()
  for (const link of snapshot.links) {
    if (link.status === 'accepted' && ['reuse','compose','merge'].includes(link.relation)) observed.add(link.target)
  }
  for (const thread of threads.values()) {
    const ids = affected(index,thread)
    const areas = new Set([''])
    for (const id of ids) {
      if (thread.current.length || thread.outcomes.length) observed.add(id)
      ancestors(id).forEach(key => areas.add(key))
    }
    for (const key of areas) {
      const stats = scope(key)
      stats.count++
      stats.importance = Math.max(stats.importance,thread.belief.priority)
      if (!settled(thread)) {
        stats.uncertainty++
        stats.research += thread.belief.priority
      }
      if (challenged(thread)) stats.contradictions++
      if (thread.expired.length || thread.reasons.length) stats.stale++
    }
  }
  for (const id of observed) {
    if (tree.byId.get(id)?.kind === 'app') for (const key of ancestors(id)) scope(key).observed++
  }
  for (const {kind,id,data} of snapshot.docs) {
    if (kind !== 'contract' || tree.byId.get(id)?.kind !== 'app' || !isContract(data)) continue
    if (data.id !== id || run(data, 'normal').result === 'Blocked') continue
    for (const key of ancestors(id)) scope(key).formal++
  }
  return (id: string, metric: Metric): Measure => reading(metric, scopes.get(id) ?? none, tree.count(id))
}

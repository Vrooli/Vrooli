import { uid, type Atlas, type Document } from '../model'
import { hierarchy, type Hierarchy } from '../plan/hierarchy'
import { isRelease, portfolio, requirements, type Release } from '../strategy/model'
import { currentComparison, savedPaths, signature, type Saved } from '../strategy/snapshot'

export type Snapshot = Pick<Atlas, 'docs' | 'tiles' | 'systems' | 'links'> & Partial<Pick<Atlas,'world'>>
export const sources = ['Text', 'Voice', 'Conversation', 'Document', 'Agent'] as const
export type Source = typeof sources[number]
export const stances = ['Supports', 'Challenges', 'Inconclusive'] as const
export const results = ['As expected', 'Mixed', 'Unexpected'] as const
export const questions = {
  hypothesis: 'Hypothesis', assumption: 'Assumption', alternative: 'Alternatives',
  benefit: 'Potential benefit', risk: 'Counterargument', unknown: 'Open question',
  investigation: 'Investigation', trigger: 'Reconsider when',
}
export type Field = keyof typeof questions
export const fields = Object.keys(questions).filter((key): key is Field => Object.hasOwnProperty.call(questions, key))
export type Structure = Partial<Record<Field, string>>
export interface Thought {
  id: string; body: string; source: Source; at: string; by: string; reference: string; checks?: string[]; comparisonId?: string
}
export interface Belief {
  id: string; thought?: string; at: string; targets: string[]; systems: string[]; structure: Structure; priority: number
}
interface Entry {
  id: string; at: string; thought: string
}
export interface Evidence extends Entry {
  stance: typeof stances[number]; finding: string; source: string; expires: string
  supersedes?: string; brief?: string
}
export interface Outcome extends Entry {
  resolution: string; result: typeof results[number]; finding: string; source: string
}
export interface Resolution extends Entry {
  choice: string; reason: string; trigger: string; review: string; basis: string
}
export interface Thread {
  thought: Thought; belief: Belief; beliefs: Belief[]; evidence: Evidence[]; decisions: Resolution[]; outcomes: Outcome[]
  current: Evidence[]; expired: Evidence[]; latest?: Resolution; reasons: string[]; revision: number; comparisonIssue?: string
}
export function blankBelief(id: string, target?: string, system?: string): Belief {
  return {id, targets: target ? [target] : [], systems: system ? [system] : [], at: '', priority: 0, structure: {}}
}
export function entry(thought: string): Entry {
  return {thought, id: uid(), at: new Date().toISOString()}
}
export function record<T extends {id: string}>(kind: string, data: T): Document & {data:T} {
  return {kind, id: data.id, data}
}
export function isRecord(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === 'object' && !Array.isArray(value)
}
export function strings(value: unknown): value is string[] {
  return Array.isArray(value) && value.every(item => typeof item === 'string')
}
export function hasText(text: string) {
  return !!text.replace(/[\s\p{Default_Ignorable_Code_Point}]/gu, '')
}
export function oneOf<T extends string>(list: readonly T[], text: unknown): text is T {
  return list.some(item => text === item)
}
const dated = (x: unknown): x is Record<string, unknown> =>
  isRecord(x) && typeof x.id === 'string' && typeof x.at === 'string' && Number.isFinite(Date.parse(x.at))
function optionalDay(value: unknown): value is string {
  if (value === '') return true
  if (typeof value !== 'string' || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return false
  const day = new Date(value)
  return Number.isFinite(day.getTime()) && isoDay(day) === value
}
function isThought(x: unknown): x is Thought {
  return dated(x) && typeof x.body === 'string' && typeof x.by === 'string' && typeof x.reference === 'string' && oneOf(sources, x.source) && (x.checks == null || strings(x.checks))
}
function isBelief(x: unknown): x is Belief {
  const shape = isRecord(x) && x.structure
  return dated(x) && strings(x.targets) && strings(x.systems) && isRecord(shape)
    && fields.every(key => shape[key] == null || typeof shape[key] === 'string')
    && typeof x.priority === 'number' && Number.isInteger(x.priority) && x.priority >= 0 && x.priority <= 5
}
function isEvidence(x: unknown): x is Evidence {
  return dated(x) && typeof x.thought === 'string' && typeof x.finding === 'string'
    && typeof x.source === 'string' && hasText(x.source) && hasText(x.finding) && optionalDay(x.expires) && oneOf(stances, x.stance)
    && (x.supersedes == null || typeof x.supersedes === 'string' && x.supersedes !== x.id) && (x.brief == null || typeof x.brief === 'string')
}
function isResolution(x: unknown): x is Resolution {
  return dated(x) && typeof x.thought === 'string' && typeof x.choice === 'string'
    && typeof x.reason === 'string' && typeof x.trigger === 'string' && optionalDay(x.review) && typeof x.basis === 'string'
}
function isOutcome(x: unknown): x is Outcome {
  return dated(x) && typeof x.thought === 'string' && typeof x.finding === 'string'
    && typeof x.source === 'string' && typeof x.resolution === 'string' && oneOf(results, x.result)
}
export function isoDay(at = new Date()) {
  return at.toISOString().slice(0,10)
}
export function title(thread: Thread) {
  const text = (thread.belief.structure.hypothesis || thread.thought.body).trim().replace(/\s+/g, ' ')
  return text.slice(0,95) + (text.length > 95 ? '…' : '')
}
export function unfiled(belief: Belief) {
  return !belief.targets.length && !belief.systems.length
}
export function challenged(thread: Thread) {
  return thread.current.some(e => e.stance === 'Challenges')
}
export function settled(thread: Thread) {
  return !!thread.latest && !thread.reasons.length
}
export function stateOf(thread: Thread) {
  if (thread.reasons.length) return 'Revisit'
  if (settled(thread)) return 'Decided'
  if (challenged(thread)) return 'Challenged'
  if (unfiled(thread.belief)) return 'Unfiled'
  return 'Open'
}

// Share the active portfolio across all plans in this immutable world snapshot.
// Saved paths and Contributors must agree even when only an ancestor was archived.
const portfolios = new WeakMap<ContextIndex,{active:string; valid:boolean; saved:Map<string,Saved>}>()
export function comparisons(index: ContextIndex) {
  const cached = portfolios.get(index)
  if (cached) return cached
  const {tiles,docs} = index.snapshot
  const book = portfolio(tiles,docs)
  const value = {active:signature(book.items),valid:!book.errors.length,saved:new Map(savedPaths(docs).map(s => [s.id,s]))}
  portfolios.set(index,value)
  return value
}

export const changedComparison = 'The comparison could not be verified against this world. Compare the current shortlist again.'
// Early generated questions carried the ID only in their source reference.
// Never infer an economic dependency from a casual mention in the thought body.
function comparisonId(thought:Thought) {
  const generated = thought.by === 'Compare paths' && thought.source === 'Text'
  const legacy = generated ? /(?:^| · )comparison ([a-zA-Z0-9_-]+)$/.exec(thought.reference)?.[1] : undefined
  const id = thought.comparisonId
  if (id === undefined) return generated ? legacy ?? '' : undefined
  return typeof id === 'string' && (!legacy || legacy===id) ? id : ''
}

/** Use document revisions, not the world revision. Edits elsewhere should leave a decision intact. */
export class ContextIndex {
  readonly tree: Hierarchy
  readonly bySystem
  readonly docs = new Map<string,Document>()
  private readonly releases = new Map<string,Release>()
  readonly assignments = new Map<string,string[]>()
  readonly links = new Map<string, Atlas['links']>()
  constructor(public snapshot: Snapshot) {
    this.tree = hierarchy(snapshot)
    this.bySystem = new Map(snapshot.systems.map(s => [s.id,s]))
    for (const d of snapshot.docs) {
      if (d.kind !== 'tile') this.docs.set(d.kind + '/' + d.id, d)
      if (d.kind === 'decision' && isRecord(d.data) && typeof d.data.target === 'string') {
        const list = this.assignments.get(d.data.target) ?? []
        list.push(d.id)
        this.assignments.set(d.data.target,list)
      }
    }
    for (const doc of this.docs.values()) {
      if (doc.kind === 'release' && this.tree.has(doc.id) && isRelease(doc.data)) this.releases.set(doc.id,doc.data)
    }
    for (const link of snapshot.links) {
      const existing = this.links.get(link.target)
      if (existing) existing.push(link)
      else this.links.set(link.target, [link])
    }
  }

  /** Unversioned records occur for derived data and on import. Keep exact input then. */
  stamp(kind: string, id: string, fallback?: unknown) {
    if (kind === 'tile') {
      const tile = this.tree.byId.get(id)
      return JSON.stringify([kind, id, tile?.name, tile?.parent, tile?.description, tile?.outcome, tile?.excludes, !!tile?.archived, ...(tile && 'checks' in tile ? [tile.checks] : [])])
    }
    if (kind === 'system') {
      const s = this.bySystem.get(id)
      return JSON.stringify([kind,id,s?.source,s?.revision,[...(s?.dependencies ?? [])].sort(),s?.missing])
    }
    const doc = this.docs.get(kind + '/' + id)
    return JSON.stringify([kind, id, doc?.revision ?? doc?.data ?? fallback])
  }

  /** Follow the same active prerequisite edges as Systems. Include missing targets so
   * restoring a prerequisite or supplying a previously absent record also invalidates the decision. */
  targets(ids: string[], providers?: Set<string>) {
    const {jobs, missing} = requirements(ids,this.releases)
    return [...jobs.keys(),...missing].flatMap(id => this.target(id,providers))
  }

  // Use the same closure for startup readiness and subsequent invalidation.
  // An unrelated repository read should never delay a standalone question.
  needsInventory(ids: string[], direct: string[] = []) {
    if (direct.length) return true
    const providers = new Set<string>()
    this.targets(ids,providers)
    return providers.size > 0
  }

  private target(id: string, providers?: Set<string>) {
    const system = (key: string) => {
      providers?.add(key)
      return this.stamp('system', key)
    }
    const refs = this.tree.path(id).map(t => this.stamp('tile', t.id))
    for (const key of this.assignments.get(id) ?? []) refs.push(this.stamp('decision',key))
    for (const link of this.links.get(id) ?? []) {
      refs.push(this.stamp('connection', link.id, link), system(link.system))
    }
    for (const kind of ['release','market-link','contract','simulation','release-check']) {
      const doc = this.docs.get(kind + '/' + id)
      if (!doc) continue
      refs.push(this.stamp(kind, id))
      if (isRecord(doc.data) && typeof doc.data.pool === 'string') refs.push(this.stamp('market', doc.data.pool))
      if (isRecord(doc.data) && strings(doc.data.providers)) {
        for (const provider of doc.data.providers) refs.push(system(provider))
      }
    }
    return refs
  }

  comparison(thought: Thought, world = this.snapshot.world) {
    const id = comparisonId(thought)
    if (id === undefined) return
    const {active,valid,saved} = comparisons(this)
    const item = saved.get(id)
    const current = valid && !!item && this.docs.get('comparison/'+id)?.data === item &&
      (world ? currentComparison(item,world,active) : signature(item.items) === active)
    return {id,current,active}
  }

  basis(thread: Thread, excludeBrief?: string) {
    const id = thread.thought.id
    const refs = [this.stamp('thought', id), this.stamp('belief', thread.belief.id)]
    const link = this.comparison(thread.thought)
    if (link) {
      refs.push(this.stamp('comparison',link.id),JSON.stringify(['shortlist',link.id,link.current,link.active]))
    }
    refs.push(...this.targets(thread.belief.targets))
    for (const system of thread.belief.systems) refs.push(this.stamp('system', system))
    for (const evidence of thread.current) if (!excludeBrief || evidence.brief !== excludeBrief) refs.push(this.stamp('evidence',evidence.id))
    for (const outcome of thread.outcomes) refs.push(this.stamp('outcome',outcome.id))
    return JSON.stringify([...new Set(refs)].sort())
  }
}

export function readThreads(records: Document[]) {
  const threads = new Map<string, Thread>()
  let unreadable = 0
  const docs = records.filter(d => ['thought','belief','evidence','resolution','outcome'].includes(d.kind))
    .sort((a,b) => (b.revision ?? 0) - (a.revision ?? 0)
      || (dated(a.data) && dated(b.data) ? String(b.data.at).localeCompare(String(a.data.at)) : 0))
  for (const {kind,id,data,revision} of docs) {
    if (kind !== 'thought') continue
    if (!isThought(data) || data.id !== id) { unreadable++; continue }
    threads.set(id,{thought:data, belief:blankBelief(id), beliefs:[], evidence:[], decisions:[], outcomes:[],
      current:[], expired:[], reasons:[], revision:revision ?? 0})
  }
  for (const {kind,id,data,revision} of docs) {
    if (kind === 'thought') continue
    if (!isRecord(data) || data.id !== id) { unreadable++; continue }
    const foreign = kind === 'belief' ? data.thought ?? id : data.thought
    const thread = typeof foreign === 'string' && threads.get(foreign)
    if (!thread) { unreadable++; continue }
    thread.revision = Math.max(thread.revision, revision ?? 0)
    if (kind==='belief' && isBelief(data)) {
      if (!thread.beliefs.length) thread.belief = data
      thread.beliefs.push(data)
    }
    else if (kind==='evidence' && isEvidence(data)) thread.evidence.push(data)
    else if (kind==='resolution' && isResolution(data)) thread.decisions.push(data)
    else if (kind==='outcome' && isOutcome(data)) thread.outcomes.push(data)
    else unreadable++
  }
  return {threads, unreadable}
}

export function understand(snapshot: Snapshot, today = isoDay()) {
  const index = new ContextIndex(snapshot)
  const {threads, unreadable} = readThreads(snapshot.docs)
  for (const thread of threads.values()) {
    const replaced = new Set(thread.evidence.map(e => e.supersedes))
    for (const e of thread.evidence) {
      if (!replaced.has(e.id)) (e.expires && e.expires < today ? thread.expired : thread.current).push(e)
    }
    thread.latest = thread.decisions[0]
    const last = thread.latest
    if (last && last.review && last.review <= today) thread.reasons.push('Review date reached')
    if (index.comparison(thread.thought)?.current === false) {
      thread.comparisonIssue = changedComparison
      if (last) thread.reasons.push(changedComparison)
    } else if (last && last.basis !== index.basis(thread)) {
      thread.reasons.push(challenged(thread) ? 'Review the challenge and changed evidence' :
        thread.expired.length ? 'Evidence expired or the context changed' : 'The evidence, outcome or linked work changed')
    }
  }
  return {index, threads, unreadable}
}
export type Understanding = ReturnType<typeof understand>

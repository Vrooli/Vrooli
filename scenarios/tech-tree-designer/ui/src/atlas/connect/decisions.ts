import { uid, type Change, type Connection, type Document, type SystemItem, type Tile, type World } from '../model'
import { record, strings } from '../strategy/model'
import { compareText, tileText } from './matching'

export const relations = {
  reuse: ['Reuse', 'Keep an existing implementation as the provider.'],
  compose: ['Compose', 'Combine independent owners behind one plan.'],
  merge: ['Merge', 'Unify these responsibilities. Check consumers before migrating.'],
  replace: ['Replace', 'Name successors, or record the gap. Keep existing owners until the cutover is reviewed.'],
  prune: ['Prune', 'Remove the selected responsibilities here. Other plan links stay intact.'],
  archive: ['Archive', 'Nominate providers for retirement. Each importer needs an exit plan.'],
  build: ['Build new', 'Plan this responsibility without an existing provider.'],
  separate: ['Keep separate', 'Exclude this pairing from the plan.'],
} satisfies Record<string, [string, string]>

export type Relation = keyof typeof relations
export function isRelation(value: unknown): value is Relation {
  return typeof value === 'string' && Object.prototype.hasOwnProperty.call(relations,value)
}

export const removal = (rel: Relation) => ['prune','archive','replace','separate'].includes(rel)
export interface Assignment {
  id: string
  type: 'assignment'
  target: string
  targetName: string
  relation: Relation
  providers: string[]
  successors: string[]
  unresolved?: boolean
  rationale: string
  createdAt: string
  author: string
  status: 'draft' | 'accepted'
  versions: Record<string, string>
  worldRevision: number
}

export const pairKinds = ['Share implementation','Adapt for this world','Keep separate','Needs evidence']
export interface Comparison {
  type: 'comparison'
  id: string
  from: string
  fromWorld: string
  fromRevision: number
  to: string
  toWorld: string
  toRevision: number
  target: string
  targetName: string
  peer: string
  peerName: string
  relation: string
  rationale: string
  createdAt: string
  author: string
}

export function isAssignment(d: unknown): d is Assignment {
  return record(d) && d.type === 'assignment' && typeof d.id === 'string' && typeof d.target === 'string' &&
    typeof d.targetName === 'string' && typeof d.createdAt === 'string' && typeof d.author === 'string' &&
    typeof d.rationale === 'string' && typeof d.worldRevision === 'number' &&
    (d.status === 'draft' || d.status === 'accepted') && record(d.versions) &&
    (d.unresolved === undefined || typeof d.unresolved === 'boolean') &&
    Object.values(d.versions).every(v => typeof v === 'string') &&
    isRelation(d.relation) && strings(d.providers) && strings(d.successors)
}
export function isComparison(d: unknown): d is Comparison {
  return record(d) && d.type === 'comparison' && typeof d.id === 'string' &&
    typeof d.from === 'string' && typeof d.fromWorld === 'string' && typeof d.fromRevision === 'number' &&
    typeof d.to === 'string' && typeof d.toWorld === 'string' && typeof d.toRevision === 'number' &&
    typeof d.target === 'string' && typeof d.targetName === 'string' && typeof d.peer === 'string' &&
    typeof d.peerName === 'string' && typeof d.relation === 'string' && pairKinds.includes(d.relation) &&
    typeof d.rationale === 'string' && typeof d.createdAt === 'string' && typeof d.author === 'string'
}

export function decisions(docs: Document[], world: World) {
  const assignments: Assignment[] = [], comparisons: Comparison[] = []
  for (const doc of docs) {
    if (doc.kind !== 'decision' || !record(doc.data) || doc.id !== doc.data.id) continue
    if (isAssignment(doc.data)) assignments.push(doc.data)
    if (isComparison(doc.data) && doc.data.from === world.id) comparisons.push(doc.data)
  }
  const latest = (a: {createdAt:string},b: {createdAt:string}) => b.createdAt.localeCompare(a.createdAt)
  return {assignments:assignments.sort(latest), comparisons:comparisons.sort(latest)}
}

export function assignmentError(relation: Relation, providers: string[], successors: string[], unresolved: boolean) {
  if (new Set(providers).size !== providers.length || new Set(successors).size !== successors.length) {
    return 'Choose distinct owners for each role.'
  }
  if (relation !== 'replace' && (successors.length || unresolved)) return 'Only a replacement can name successors or a gap.'
  if (relation === 'build') return providers.length ? 'A new build has no existing provider.' : ''
  if (!providers.length) return 'Select a provider.'
  if (relation === 'reuse' && providers.length !== 1) return 'Select one owner to reuse or choose Compose.'
  if ((relation === 'compose' || relation === 'merge') && providers.length < 2) return 'Select at least two owners.'
  if (relation === 'replace') {
    if (successors.length && unresolved) return 'Clear the unresolved gap before naming successors.'
    if (!successors.length && !unresolved) return 'Name a successor or record an unresolved gap.'
    if (successors.some(id => providers.includes(id))) return 'A departing provider cannot be its own successor.'
  }
  return ''
}

export function outdated(assignment: Assignment, systems: Map<string,SystemItem>) {
  return [...assignment.providers,...assignment.successors].some(id => {
    const item = systems.get(id)
    return !item || item.missing || item.planned || assignment.versions[id] !== (item.revision ?? '')
  })
}

/** Turn a draft into one reviewable change set. Keep unrelated targets and
 * accepted providers outside a targeted removal. A gap cannot confer coverage. */
export function reviewChanges(draft: Assignment, links: Connection[], systems: Map<string,SystemItem>): Change[] {
  if (draft.status !== 'draft' || !draft.rationale.trim()) throw new Error('Review requires a draft with a reason.')
  const error = assignmentError(draft.relation,draft.providers,draft.successors,!!draft.unresolved)
  if (error) throw new Error(error)
  if (outdated(draft,systems)) throw new Error('Refresh and revise the proposal against the current inventory.')
  const existing = links.filter(link => link.target === draft.target && ['proposed','accepted'].includes(link.status))
  if (new Set(existing.map(link => link.system)).size !== existing.length) {
    throw new Error('Resolve duplicate provider links for this plan before reviewing it.')
  }
  const retiring = removal(draft.relation)
  const next = retiring ? draft.successors : draft.providers
  const changes: Change[] = []
  const replacement = next.length === 1 ? 'reuse' : 'compose'
  for (const link of existing) {
    if (next.includes(link.system)) continue
    if (retiring && !draft.providers.includes(link.system)) continue
    changes.push({kind:'connection', id:link.id, remove:true, data:{}})
  }
  for (const system of next) {
    const current = existing.find(link => link.system === system)
    const item = systems.get(system)
    if (!item || item.missing || item.planned) throw new Error('Refresh and select an available provider.')
    const data: Connection = {
      ...current, id:current?.id ?? uid(), target:draft.target, system,
      relation:retiring ? replacement : draft.relation,
      status:'accepted', rationale:draft.rationale, revision:item.revision,
      evidence:[...new Set([...(current?.evidence ?? []), ...(item.manifest ? [item.manifest] : [])])],
      decision:draft.id,
    }
    changes.push({kind:'connection',id:data.id,data})
  }
  changes.push({kind:'decision', id:draft.id, data:{...draft,status:'accepted'}})
  return changes
}

export function providerIndex(links: Connection[]) {
  const providers = new Map<string,string[]>()
  for (const link of links) {
    if (link.status !== 'accepted' || !['reuse','compose','merge'].includes(link.relation)) continue
    const ids = providers.get(link.target) ?? []
    if (!ids.includes(link.system)) ids.push(link.system)
    providers.set(link.target, ids)
  }
  return providers
}

export function compareEntries(
  tile: Tile, entries: Tile[], from: Map<string,string[]>, to: Map<string,string[]>, history: Comparison[], a: World, b: World,
) {
  const similarities = compareText(tileText(tile), entries.map(tileText))
  const saved = new Map<string, Comparison>()
  for (const d of history) {
    if (d.from === a.id && d.to === b.id && d.target === tile.id && !saved.has(d.peer)) saved.set(d.peer,d)
  }
  const owners = from.get(tile.id) ?? []
  return entries.map((entry,i) => {
    const {cosine,words} = similarities[i] ?? {cosine:0,words:[]}
    const same = (to.get(entry.id) ?? []).some(id => owners.includes(id))
    const shared = tile.id === entry.id
    const decision = saved.get(entry.id)
    const stale = !!decision && (decision.toRevision !== b.revision || decision.fromRevision+1 !== a.revision)
    const score = cosine + Number(shared) + (same ? .24 : 0)
    const hint = decision ? (stale ? 'Recheck · ' : '') + decision.relation :
      shared ? 'Shared entry' : same ? 'Shared provider' : words[0] ?? 'No shared signal'
    return {entry,cosine,words,same,shared,decision,stale,score,hint}
  }).sort((x,y) => y.score - x.score || x.entry.id.localeCompare(y.entry.id))
}

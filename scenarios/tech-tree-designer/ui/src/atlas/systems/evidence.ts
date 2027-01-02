import type { Atlas, Document, Tile } from '../model'
import { record } from '../strategy/model'
import { isAssignment, outdated, type Assignment } from '../connect/decisions'
import { estimate, releases, trail } from './graph'
import { example, faults, run, type Contract, type Fault, type Outcome } from './simulation'

export interface Receipt {
  id: string
  revision: number
  at: string
  subject: string
  contract: Contract
  fault: Fault
  result: Outcome
  previous?: Receipt
}

export function isContract(value: unknown): value is Contract {
  return record(value) && typeof value.id === 'string' && typeof value.revision === 'number' &&
    (value.mode === 'handoff' || value.mode === 'review' || value.mode === 'reservation') &&
    typeof value.guard === 'boolean' && typeof value.deduplicate === 'boolean' &&
    typeof value.actor === 'string' && typeof value.operation === 'string' &&
    typeof value.item === 'string' && typeof value.rule === 'string' &&
    typeof value.capacity === 'number' && typeof value.owner === 'string' &&
    typeof value.required === 'string' && typeof value.provided === 'string' && typeof value.payload === 'string'
}

export function isFault(value: string): value is Fault {
  return Object.prototype.hasOwnProperty.call(faults, value)
}

function isReceipt(value: unknown): value is Receipt {
  return record(value) && typeof value.subject === 'string' && typeof value.at === 'string' &&
    typeof value.fault === 'string' && isFault(value.fault) && isContract(value.contract) &&
    value.id === value.contract.id && value.revision === value.contract.revision &&
    (!value.previous || (record(value.previous) && !value.previous.previous && isReceipt(value.previous))) &&
    run(value.contract, value.fault).result === value.result
}

export function contractFor(id: string, docs: Document[], tiles: Map<string,Tile>): Contract {
  const saved = docs.find(doc => doc.kind === 'contract' && doc.id === id)?.data
  if (isContract(saved)) return saved
  const handoff = trail(tiles, id).some(t => t.id === 'seat-handoff' || t.name === 'Seat handoff')
  const owner = releases(docs).find(a => a.id === id)?.providers[0]
  return example(id, handoff ? 'handoff' : 'review', owner)
}

export function receiptFor(id: string, docs: Document[]) {
  const value = docs.find(d => d.id === id && d.kind === 'simulation')?.data
  return isReceipt(value) ? value : undefined
}

function latestDecision(id: string, docs: Document[], acceptedOnly=false): Assignment | undefined {
  let latest: Assignment | undefined
  for (const {kind, data} of docs) {
    if (kind === 'decision' && isAssignment(data) && data.target === id && (!acceptedOnly || data.status==='accepted') && (!latest || data.createdAt > latest.createdAt)) latest = data
  }
  return latest
}

function disagrees(providers: string[], decision: Assignment) {
  switch (decision.relation) {
    case 'build': return providers.length > 0
    case 'prune': return true
    case 'separate':
    case 'archive': return decision.providers.some(p => providers.includes(p))
    // Replacement edits a subset. Unaffected providers survive the change.
    // The complete accepted set is checked independently below.
    case 'replace': return !!decision.unresolved || decision.providers.some(p => providers.includes(p))
      || decision.successors.some(p => !providers.includes(p))
    case 'reuse':
    case 'compose':
    case 'merge': return !sameSet(providers, decision.providers)
  }
}
function sameSet(a: string[], b: string[]) {
  return a.length === b.length && a.every(id => b.includes(id))
}

// An estimate edit on an unrelated branch must not invalidate this run.
// Stable object order also survives a server round trip through a JSON map.
function canonical(data: unknown): string {
  return JSON.stringify(data, (_key, value: unknown) => record(value) ?
    Object.fromEntries(Object.keys(value).sort().map(k => [k, value[k]])) : value)
}

type Context = Pick<Atlas, 'docs'|'links'|'systems'|'world'>

export function subject(atlas: Context, tiles: Map<string, Tile>, contract: Contract) {
  const {docs, links, world, systems} = atlas
  const closure = estimate(releases(docs), tiles, contract.id)
  const ids = [...new Set([...closure.items.map(item => item.id), contract.id])]
  return canonical(['atlas-operation/1', world.id, closure.failed, ids.map(id => {
    const release = closure.items.find(item => item.id === id)
    const decision = latestDecision(id, docs)
    const reviewed = latestDecision(id,docs,true)
    const assignments = links.filter(link => link.target === id).sort((a,b) => a.id.localeCompare(b.id))
    const providers = [...new Set([...(release?.providers ?? []), ...assignments.map(link => link.system)])].sort()
    const binding = providers.map(provider => [provider, systems.find(s => s.id === provider)?.revision])
    const placement = trail(tiles, id).map(tile => [tile.id, tile.name, tile.description, tile.outcome, tile.excludes, tile.archived])
    return [placement, release?.deps, release?.providers, decision, reviewed, assignments, binding,
      id === contract.id ? contract : contractFor(id, docs, tiles)]
  })])
}

export function checkScope(atlas: Context, tiles: Map<string, Tile>, root: string) {
  const list = releases(atlas.docs)
  const summary = estimate(list, tiles, root)
  const onList = list.some(v => v.id === root)
  const ids = summary.items.map(item => item.id)
  if (summary.failed && onList) ids.unshift(summary.failed)
  if (!ids.length) ids.push(root)
  const systems = new Map(atlas.systems.map(item => [item.id,item]))
  const rows = ids.map(id => {
    const item = list.find(a => a.id === id)
    const contract = contractFor(id, atlas.docs, tiles)
    const last = receiptFor(id, atlas.docs)
    const decision = latestDecision(id, atlas.docs)
    const providers = item?.providers ?? []
    const accepted = atlas.links.filter(link => link.target === id && link.status === 'accepted' &&
      ['reuse', 'compose', 'merge'].includes(link.relation))
    // A matching draft cannot clear an unresolved, accepted obligation.
    const reviewed = latestDecision(id,atlas.docs,true)
    const conflict = item && ((decision && disagrees(providers,decision)) ||
      (reviewed && disagrees(providers,reviewed)) ||
      (accepted.length > 0 && !sameSet(providers, accepted.map(l => l.system))))
    const stale = !!last && last.subject !== subject(atlas, tiles, contract)
    const unknown = providers.filter(p => !atlas.systems.some(s => s.id === p && !s.missing))
    const recheck = (decision && outdated(decision,systems)) || (reviewed && outdated(reviewed,systems)) || accepted.some(link => link.revision && link.revision !== systems.get(link.system)?.revision)
    const traces = {
      normal:run(contract, 'normal'), missing:run(contract, 'missing'),
      duplicate:run(contract, 'duplicate'), lost:run(contract, 'lost'), outage:run(contract, 'outage'),
    }
    const issues: string[] = []
    if (!tiles.has(id) || (summary.failed === id && onList)) issues.push('Missing')
    if (Object.values(traces).some(t => t.result === 'Counterexample')) issues.push('Counterexample')
    if (Object.values(traces).some(t => t.result === 'Blocked')) issues.push('Blocked')
    if (traces.normal.result === 'Held') issues.push('No successful request')
    if (conflict) issues.push('Conflict')
    if (stale) issues.push('Retest')
    if (recheck) issues.push('Recheck')
    if (unknown.length) issues.push('Provider unavailable')
    return {
      id, name:tiles.get(id)?.name ?? id, contract, traces, providers, unknown, decision, accepted,
      requires:item?.deps ?? [], conflict:!!conflict, prior:stale ? 'Stale' : last?.result ?? 'None',
      check:issues[0] ?? 'Mock only', issues, verified:null,
    }
  })
  return {
    format:'atlas-check/1', environment:'Local simulation', world:atlas.world.name,
    revision:atlas.world.revision, worldId:atlas.world.id, root,
    executionAuthorized:false, aggregate:'Unverified', ownerChecks:'Not connected',
    error:onList ? summary.error : undefined, rows,
  }
}

export function exportPacket(name: string, packet: unknown) {
  const url = URL.createObjectURL(new Blob([JSON.stringify(packet, null, 2)], {type:'application/json'}))
  const link = document.createElement('a')
  link.href = url
  link.download = name + '.json'
  link.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

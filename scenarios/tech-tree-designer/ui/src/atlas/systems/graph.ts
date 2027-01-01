import type { Document, SystemItem, Tile } from '../model'
import { isRelease, requirements, type Release } from '../strategy/model'

export const limit = 12
export const money = (amount: number) => amount.toLocaleString('en-US', {
  style: 'currency', currency: 'USD', maximumFractionDigits: 0,
})

export function releases(docs: Document[]) {
  const list: Release[] = []
  for (const d of docs) {
    if (d.kind === 'release' && isRelease(d.data)) list.push(d.data)
  }
  return list
}

export function initialRelease(id: string, docs: Document[], provider?: string): Release {
  const data = docs.find(d => d.kind === 'market-link' && d.id === id)?.data
  const pool = data && typeof data === 'object' && 'pool' in data && typeof data.pool === 'string' ? data.pool : ''
  return {
    id, deps: [], providers: provider ? [provider] : [], weeks: 4, cost: 0, costUnknown:true, reach: 0,
    win: 0, margin: 70, pressure: 50, pool, note: '',
  }
}

export function trail(index: Map<string, Tile>, id: string) {
  const path: Tile[] = []
  let tile = index.get(id)
  while (tile && !path.includes(tile)) {
    path.unshift(tile)
    tile = index.get(tile.parent)
  }
  return path
}

export function available(index: Map<string, Tile>, id: string) {
  return index.has(id) && trail(index, id).every(tile => !tile.archived)
}

export interface Estimate {
  items: Release[]
  weeks: number
  cost: number
  costUnknown: boolean
  error?: string
  failed?: string
  consumer?: string
}

// One crew works serially. A shared prerequisite is paid once. Inventory references
// are hypotheses about reuse, never an implicit discount or a required release.
export function estimate(list: Release[], tiles: Map<string, Tile>, target: string): Estimate {
  const active = list.filter(a => available(tiles, a.id))
  const byId = new Map(active.map(a => [a.id, a]))
  const {jobs, missing, cycle, weeks, cost} = requirements([target], byId)
  const items = [...jobs.values()]
  const summary = {items, weeks, cost, costUnknown:items.some(item => item.costUnknown)}
  if (cycle) return {...summary, error:'Circular dependency'}
  const failed = [...missing][0]
  if (!failed) return summary
  const reason = list.some(a => a.id === failed) ? 'Archived prerequisite' : 'Missing prerequisite'
  const consumer = items.find(a => a.deps.includes(failed))?.id
  return {...summary, failed, consumer, error: reason + ' · ' + (tiles.get(failed)?.name ?? failed)}
}

// Zero is a valid estimate. If an input is missing, report only the known
// subtotal and leave the decision to the person setting the assumptions.
export function price(value: Pick<Release, 'cost' | 'costUnknown'>) {
  if (!value.costUnknown) return money(value.cost)
  return value.cost ? '≥ ' + money(value.cost) : 'Cost unknown'
}

export function estimatedRelease(docs: Document[], tiles: Tile[], target: string) {
  return estimate(releases(docs), new Map(tiles.map(tile => [tile.id, tile])), target)
}

// A provider and a proposed release can have the same ID. The namespace is
// part of the vertex key, both for layout and keyboard selection.
export type Vertex = {key: string; id: string; level: number; app?: Release}
export type Line = {from: string; to: string; provider: boolean}
export const appKey = (id: string) => 'app/' + id
export const supplierKey = (id: string) => 'system/' + id

export function topology(list: Release[]) {
  const levels = new Map<string, number>()
  const apps = new Map(list.map(a => [a.id, a]))
  function level(id: string): number {
    const prior = levels.get(id)
    if (prior !== undefined) return prior
    levels.set(id, 0)
    const dependencies = apps.get(id)?.deps ?? []
    const next = 1 + Math.max(0, ...dependencies.filter(d => apps.has(d)).map(level))
    levels.set(id, next)
    return next
  }
  const providers = [...new Set(list.flatMap(a => a.providers))]
  const vertices: Vertex[] = [
    ...providers.map(id => ({key: supplierKey(id), id, level: 0})),
    ...list.map(app => ({key: appKey(app.id), id: app.id, level: level(app.id), app})),
  ]
  const lines: Line[] = list.flatMap(a => [
    ...a.providers.map(id => ({from: supplierKey(id), to: appKey(a.id), provider: true})),
    ...a.deps.map(id => ({from: appKey(id), to: appKey(a.id), provider: false})),
  ])
  const columns = Array.from({length: 1 + Math.max(0, ...levels.values())}, (_, n) =>
    vertices.filter(v => v.level === n)).filter(column => column.length > 0)

  // Align suppliers with the average position of their consumers to reduce crossings.
  const consumers = new Map<string, number[]>()
  for (const column of [...columns].reverse()) {
    const position = (v: Vertex) => {
      const hits = consumers.get(v.key)
      return hits ? hits.reduce((x, y) => x + y, 0) / hits.length : 1
    }
    column.sort((a, b) => position(a) - position(b) || (b.app?.providers.length ?? 0) - (a.app?.providers.length ?? 0))
    column.forEach((v, i) => {
      for (const line of lines) {
        if (line.to === v.key) {
          consumers.set(line.from, [...(consumers.get(line.from) ?? []), (i + 0.5) / column.length])
        }
      }
    })
  }
  return {columns, lines, vertices}
}

export type Source = 'declared' | 'import' | 'all'
export type Edge = NonNullable<SystemItem['edges']>[number] & {from: string}

export function inventory(items: SystemItem[], source: Source) {
  const ordered = [...items].sort((a,b) => Number(!!a.missing) - Number(!!b.missing))
  const nodes = new Map(ordered.map((item, i) => [
    item.id, {item, n: i + 1, incoming: new Array<Edge>(), outgoing: new Array<Edge>()},
  ]))
  let total = 0
  for (const item of items) {
    const dependencies = Array.isArray(item.dependencies) ? item.dependencies : []
    const edges = item.edges ?? dependencies.map(to => ({
      to, kind: item.imports?.includes(to) ? 'import' : 'declared',
    }))
    for (const e of edges) {
      if (source !== 'all' && source !== e.kind) continue
      const edge = {...e, from: item.id}
      nodes.get(item.id)?.outgoing.push(edge)
      nodes.get(e.to)?.incoming.push(edge)
      total++
    }
  }
  return {nodes, total}
}

export type Inventory = ReturnType<typeof inventory>
export type Peer = NonNullable<ReturnType<Inventory['nodes']['get']>>

// Walk reverse edges breadth first so every impacted app is shown exactly
// once, with a shortest path to the changed provider, even across cycles.
export function traceImpact(graph: Inventory, id: string) {
  const paths = new Map([[id, [id]]])
  for (const [key, path] of paths) {
    for (const {from} of graph.nodes.get(key)?.incoming ?? []) {
      if (!paths.has(from)) paths.set(from, [from, ...path])
    }
  }
  paths.delete(id)
  return paths
}

import type { Connection, SystemItem, Tile } from '../model'

/** Repository slug and manifest title are both searchable, even after rebranding. */
export function systemTitle(item: SystemItem) {
  if (item.kind !== 'scenario' || item.planned) return item.name
  const title = item.id.replace(/-/g, ' ').replace(/\b\w/g, c => c.toUpperCase())
  return title.toLowerCase() === item.name.toLowerCase() ? item.name : title
}

const common = new Set(('a an the by of on in to or for and from at with will would can may could about is are be that ' +
  'this their these them its they when who what where how same other more before after each any next ' +
  'only one app apps manager management service platform tool scenario vrooli user system create help allow make ' +
  'provide use new team see pass request student class give need all it through include').split(' '))

// Related concepts contribute to similarity but never duplicate a shared word
// in the evidence count. These are deliberately small, inspectable groups.
const groups = [
  'handoff transfer swap return exchange release', 'seat device control holder',
  'school education teacher classroom instructor learning', 'allocate assign lease reserve reservation booking',
  'slot turn time schedule scheduling', 'appeal refusal denied reject',
  'grant authorization authorize authority access permission identity', 'session conversation thread chat',
  'recover recovery reclaim reconcile reconnect', 'monitor monitoring observability telemetry dashboard',
  'report reporting metrics measure analytics', 'quality inspect inspector audit auditor testing test reviewer validation',
  'plan planning planner strategy', 'coordination orchestration workflow automation', 'simulation simulate simulator model',
  'network connectivity internet', 'notification notifier messaging inbox message alert',
  'forecasting predict prediction', 'maintenance health repair', 'research knowledge discovery search',
  'deployment deploy hosting cloud', 'mobile phone android', 'console terminal shell', 'agent assistant ai',
  'image photo picture imaging',
]
const concepts = new Map<string, string>()
for (const group of groups) {
  const [key, ...words] = group.split(' ')
  if (key) for (const word of [key, ...words]) concepts.set(word, '≈ ' + key)
}

function terms(text: string) {
  const result = new Map<string, number>()
  for (const token of text.toLowerCase().match(/[\p{L}\d]+/gu) ?? []) {
    const word = token.length > 4 && !token.endsWith('ss') ? token.replace(/s$/, '') : token
    if (common.has(word)) continue
    result.set(word, 1)
    const group = concepts.get(word)
    if (group) result.set(group, .86)
  }
  return result
}

export function compareText(query: string, descriptions: string[]) {
  const input = terms(query)
  const vectors = descriptions.map(terms)
  const frequency = new Map<string, number>()
  const corpus = [input, ...vectors]
  for (const vector of corpus) {
    for (const term of vector.keys()) frequency.set(term, (frequency.get(term) ?? 0) + 1)
  }
  for (const vector of corpus) {
    let squares = 0
    for (const [term, value] of vector) {
      const weight = value * (1 + Math.log((1 + corpus.length) / (1 + (frequency.get(term) ?? 0))))
      vector.set(term, weight)
      squares += weight * weight
    }
    const norm = Math.sqrt(squares)
    for (const [term, value] of vector) vector.set(term, value / norm)
  }
  return vectors.map(vector => {
    const hits: [string, number][] = []
    const covered = new Set<string>()
    let cosine = 0
    for (const [term, value] of input) {
      const product = value * (vector.get(term) ?? 0)
      if (!product) continue
      hits.push([term, product])
      cosine += product
      const group = concepts.get(term)
      if (group) covered.add(group)
    }
    const words = hits.sort((a,b) => b[1]-a[1]).map(hit => hit[0]).filter(word => !covered.has(word))
    return { cosine: Math.min(1, cosine), words }
  })
}

export interface Lead {
  item: SystemItem
  link?: Connection
  score: number
  cosine: number
  words: string[]
  exact: boolean
  cited: boolean
  clear: boolean
  edges: string[]
}

export function linkLabel(lead: Lead) {
  const role = lead.link?.role
  if (typeof role === 'string' && role.trim()) return role
  if (lead.link) return lead.link.status === 'accepted' ? 'Accepted provider' : 'Proposed provider'
  if (lead.exact) return 'Same name'
  if (lead.cited) return 'Design reference'
  return lead.words.slice(0, 2).join(' · ') || (lead.edges.length ? 'Dependency only' : 'No shared signal')
}

const normalize = (value: string) => value.trim().toLowerCase().replace(/[-_\s]+/g, ' ')
export function tileText(tile: Tile) {
  return [tile.name, tile.description, tile.outcome, ...(Array.isArray(tile.aliases) ? tile.aliases : [])].join(' ')
}

export function rank(
  tile: Tile, systems: SystemItem[], links: Connection[], tiles: Map<string,Tile>, query = '',
): Lead[] {
  const byId = new Map(systems.map(item => [item.id, item]))
  const assigned = new Map<string, Connection>()
  const neighbors = new Set<string>()
  for (const link of links) {
    if (link.status !== 'accepted' && link.status !== 'proposed') continue
    if (link.target === tile.id) assigned.set(link.system, link)
    const other = tiles.get(link.target)
    if (other && !other.archived && (other.id === tile.id || other.parent === tile.id ||
      tile.parent === other.id || (tile.parent && tile.parent === other.parent))) neighbors.add(link.system)
  }
  const search = query.trim()
  const text = compareText(search || tileText(tile), systems.map(item =>
    [systemTitle(item),item.name,item.description].join(' ')))
  const name = normalize(search || tile.name)
  const references = [tile.ref, tile.source]
  return systems.map((item, i) => {
    const {words, cosine} = text[i] ?? {words:[], cosine:0}
    const exact = [item.name,item.id,systemTitle(item)].some(value => normalize(value) === name)
    const link = search ? undefined : assigned.get(item.id)
    const cited = !search && references.some(ref => typeof ref === 'string' && ref.startsWith(`scenarios/${item.id}/`))
    const edges: string[] = []
    for (const id of neighbors) {
      const neighbor = byId.get(id)
      if (!neighbor || neighbor.id === item.id) continue
      for (const from of [item,neighbor]) {
        const to = from === item ? neighbor : item
        const edge = from.edges?.find(e => e.to === to.id && e.kind === 'declared')
        if (from.imports?.includes(to.id)) edges.push(`${systemTitle(from)} imports ${systemTitle(to)}`)
        if (edge) edges.push(`${systemTitle(from)} lists ${systemTitle(to)} (${edge.required ? 'required' : 'optional'})`)
      }
    }
    const clear = !item.missing && !item.planned && (!!link || exact ||
      (words.length >= 2 && cosine >= .27) || (words.length >= 3 && cosine >= .19))
    const score = cosine + Number(exact) + Number(!!link) + (cited ? .12 : 0) + Math.min(.05, edges.length * .025)
    return {item,link,score,cosine,words,cited,clear,exact,edges}
  }).sort((a,b) => b.score - a.score || a.item.id.localeCompare(b.item.id))
}

export function defaultTarget(tiles: Tile[], links: Connection[], active: (id:string) => boolean, system = '') {
  if (system) {
    for (const status of ['accepted','proposed']) {
      const mapped = links.find(link=>link.system===system && link.status===status && active(link.target))
      if (mapped) return mapped.target
    }
  }
  // Start on the richest authored comparison in the current world.
  const counts = new Map<string,number>()
  for (const link of links) {
    if ((link.status==='accepted' || link.status==='proposed') && active(link.target)) counts.set(link.target, (counts.get(link.target) ?? 0) + 1)
  }
  return [...counts].sort((a,b) => b[1] - a[1])[0]?.[0] ??
    tiles.find(tile => tile.kind === 'capability' && active(tile.id))?.id ??
    tiles.find(tile => active(tile.id))?.id
}

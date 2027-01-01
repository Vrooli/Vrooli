import type { Atlas, Change, Connection, NodeKind, SystemItem, Tile } from '../model'

export const kinds: NodeKind[] = ['sector', 'domain', 'capability', 'app']
export const labels: Record<NodeKind, string> = {
  sector: 'Sector', domain: 'Domain', capability: 'Capability', app: 'Application',
}
export const plural: Record<NodeKind, string> = {
  sector: 'Sectors', domain: 'Domains', capability: 'Capabilities', app: 'Applications',
}
export const sectors = [
  '#29dbab', '#46aaff', '#ffac38', '#a387ff', '#87d652', '#26c5e5', '#ff6f9b', '#18d6c5',
  '#767aff', '#e59e67', '#c3cf46', '#ff724d', '#22ce87', '#568dff', '#da68ed', '#ff943c',
  '#38bbdc', '#b087ff', '#ff5e73', '#29d9bd',
]
const formatter = new Intl.NumberFormat('en-US')
export const fmt = (value:number) => formatter.format(value)
export const normalize = (text: string) => text.trim().replace(/\s+/g, ' ').toLowerCase()
export function exactInventoryNames(systems:SystemItem[]) {
  const names = new Map<string,string>()
  for (const item of systems) {
    if (item.planned || item.missing) continue
    names.set(normalize(item.name),item.id)
    names.set(normalize(item.id.replace(/-/g,' ')),item.id)
  }
  return names
}

export const childKind = (tile?: Tile) => tile ? kinds[kinds.indexOf(tile.kind) + 1] : 'sector'
export const changeTile = (data: Tile): Change => ({ kind: 'tile', id: data.id, data })

export interface Summary {
  apps: number
  mapped: number
  matches: number
}
const empty = { apps: 0, mapped: 0, matches: 0 }
const none: Tile[] = []

/** Aggregate groups once. Each app has only its existing tile and an entry in its parent. */
export class Hierarchy {
  readonly byId = new Map<string, Tile>()
  readonly archived: Tile[] = []
  readonly firstMatch: Map<string, string>
  private readonly groups = new Map<string, Tile[]>()
  private readonly totals = new Map<string, Summary>()
  private readonly linked = new Set<string>()
  private readonly colors = new Map<string, string>()
  private readonly exact = new Set<string>()
  private readonly active = new Set<string>()

  constructor(tiles: Tile[], links: Connection[] = [], systems: SystemItem[] = []) {
    this.firstMatch = exactInventoryNames(systems)
    for (const link of links) {
      if (link.status === 'accepted' && ['reuse', 'compose', 'merge'].includes(link.relation)) {
        this.linked.add(link.target)
      }
    }
    for (const tile of tiles) {
      this.byId.set(tile.id, tile)
      if (tile.archived) {
        this.archived.push(tile)
        continue
      }
      const siblings = this.groups.get(tile.parent)
      if (siblings) siblings.push(tile)
      else this.groups.set(tile.parent, [tile])
    }
    const build = (id: string, color: string, depth: number): Summary => {
      const total = { ...empty }
      this.active.add(id)
      const siblings = this.children(id)
      siblings.sort((a, b) => (a.order ?? 0) - (b.order ?? 0))
      for (const [index, tile] of siblings.entries()) {
        // Invalid ancestry cannot recurse forever or expose an archived app.
        if (tile.kind !== kinds[depth]) continue
        if (tile.kind === 'app') {
          if (this.firstMatch.size && this.firstMatch.has(normalize(tile.name))) {
            this.exact.add(tile.id)
            total.matches++
          }
          total.apps++
          if (this.linked.has(tile.id)) total.mapped++
        } else {
          const hue = tile.kind === 'sector' ? tile.color ?? sectors[index % sectors.length] : color
          const safe = hue && /^#[\da-f]{6}$/i.test(hue) ? hue : '#8397ad'
          this.colors.set(tile.id, safe)
          const child = build(tile.id, safe, depth + 1)
          total.apps += child.apps
          total.mapped += child.mapped
          total.matches += child.matches
        }
      }
      this.totals.set(id, total)
      return total
    }
    build('', '#b4ef8a', 0)
  }

  children(id = ''): Tile[] { return this.groups.get(id) ?? none }
  childLabel(id = '') {
    const children = this.children(id)
    const kind = childKind(this.byId.get(id))
    if (!kind || !children.length) return ''
    const label = children.length===1 ? labels[kind] : plural[kind]
    return fmt(children.length)+' '+label.toLowerCase()
  }

  has(id: string): boolean {
    const tile = this.byId.get(id)
    return this.active.has(id) || (tile?.kind === 'app' && !tile.archived && this.active.has(tile.parent))
  }

  path(id: string): Tile[] {
    const chain: Tile[] = []
    let item = this.byId.get(id)
    while (item && chain.length < kinds.length) {
      chain.unshift(item)
      item = this.byId.get(item.parent)
    }
    return chain
  }

  color(tile: Tile): string { return this.colors.get(tile.kind === 'app' ? tile.parent : tile.id) ?? '#8397ad' }
  count(id: string): number { return this.totals.get(id)?.apps ?? (this.has(id) ? 1 : 0) }
  summary(id = ''): Summary {
    return this.totals.get(id) ?? (this.has(id)
      ? { apps: 1, mapped: Number(this.linked.has(id)), matches: Number(this.exact.has(id)) }
      : empty)
  }
}

// Both the inspector sheet and map can be open. Share the index for the immutable snapshot.
const snapshots = new WeakMap<Tile[], {links: Connection[]; systems: SystemItem[]; tree: Hierarchy}>()
export function hierarchy({tiles, links, systems}: Pick<Atlas, 'tiles'|'links'|'systems'>) {
  const prior = snapshots.get(tiles)
  if (prior && prior.links === links && prior.systems === systems) return prior.tree
  const tree = new Hierarchy(tiles, links, systems)
  snapshots.set(tiles, {links, systems, tree})
  return tree
}

export interface Placement { parent: string; before?: string }
export function drop(tree: Hierarchy, item: Tile, target: Tile): Placement | undefined {
  let anchor: Tile | undefined = target
  while (anchor && kinds.indexOf(anchor.kind) > kinds.indexOf(item.kind)) anchor = tree.byId.get(anchor.parent)
  if (!anchor || anchor.id === item.id) return
  if (anchor.kind === item.kind) return { parent: anchor.parent, before: anchor.id }
  if (childKind(anchor) === item.kind) return { parent: anchor.id }
}

export function validateTile(tree: Hierarchy, tile: Tile): string {
  if (!tile.name.trim()) return 'Enter a name.'
  if (!tree.has(tile.parent) || childKind(tree.byId.get(tile.parent)) !== tile.kind) {
    return 'Choose an active parent one level above this item.'
  }
  const name = normalize(tile.name)
  const duplicate = tree.children(tile.parent).some(t => t.id !== tile.id && normalize(t.name) === name)
  return duplicate ? 'This name is already in use under the selected parent.' : ''
}

/** Preserve existing order keys on ordinary edits. Only resequence a run when two keys collide. */
export function placementChanges(tree: Hierarchy, tile: Tile, position: number): Change[] {
  const siblings = tree.children(tile.parent)
  const current = siblings.findIndex(t => t.id === tile.id)
  if (current >= 0 && current === position) return [changeTile(tile)]
  const others = siblings.filter(t => t.id !== tile.id)
  const previous = others[position - 1], next = others[position]
  const low = previous?.order ?? 0, high = next?.order ?? 0
  const key = !next ? low + 1 : !previous ? high - 1 : (low + high) / 2
  if ((!next || key < high) && (!previous || key > low)) {
    return [changeTile({ ...tile, order: key })]
  }
  others.splice(position, 0, tile)
  return others.flatMap((t, order) => t.id === tile.id || order !== t.order
    ? [changeTile({ ...t, order })] : [])
}

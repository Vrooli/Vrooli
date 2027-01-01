import {systemTitle} from '../connect/matching'
import {useMemo} from 'react'
import {useAtlas} from '../context'
import type {Tile} from '../model'
import {available, releases} from './graph'
import {settingsFor} from '../strategy/model'

// The graph, actions and open dialog read the same immutable snapshot.
// Keep a single placement index even on the 200,000-app scale study.
const indexes = new WeakMap<Tile[],Map<string,Tile>>()
function byId(tiles: Tile[]) {
  const cached = indexes.get(tiles)
  if (cached) return cached
  const index = new Map<string,Tile>()
  for (const tile of tiles) index.set(tile.id,tile)
  indexes.set(tiles,index)
  return index
}

export function usePlan() {
  const {docs, systems, tiles} = useAtlas()
  return useMemo(() => {
    const index = byId(tiles)
    const systemsById = new Map(systems.map(system => [system.id, system]))
    const list = releases(docs).sort((a,b) => (index.get(a.id)?.order ?? 0) - (index.get(b.id)?.order ?? 0))
    const active = list.filter(a => available(index, a.id))
    const settings = settingsFor(docs)
    const name = (id: string) => index.get(id)?.name ?? id
    const supplier = (id: string) => { const item = systemsById.get(id); return item ? systemTitle(item) : id }
    return {list, active, index, systemsById, settings, name, supplier}
  }, [docs, systems, tiles])
}

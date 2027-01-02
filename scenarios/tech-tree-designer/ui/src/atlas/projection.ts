import type { Change, Connection, Document, Tile } from './model'

function isTile(data:unknown): data is Tile {
  return !!data && typeof data === 'object' && 'name' in data && typeof data.name === 'string'
    && 'id' in data && typeof data.id === 'string' && 'parent' in data && typeof data.parent === 'string'
    && 'kind' in data && ['sector','domain','capability','app'].includes(String(data.kind))
}

function isLink(data:unknown): data is Connection {
  return !!data && typeof data === 'object' && 'target' in data && typeof data.target === 'string'
    && 'system' in data && typeof data.system === 'string' && 'status' in data && typeof data.status === 'string'
}

export function project(docs: Document[]) {
  const tiles: Tile[] = [], links: Connection[] = []
  for (const {kind,data} of docs) {
    if (kind==='tile' && isTile(data)) tiles.push(data)
    if (kind==='connection' && isLink(data)) links.push(data)
  }
  return {tiles,links}
}

// Identity includes kind. A release and its tile often have the same ID.
export function docKey({kind,id}: Pick<Document,'kind'|'id'>) { return `${kind}:${id}` }
export function applyChanges(docs: Document[], changes: Change[], revision:number) {
  const records = new Map(docs.map(doc=>[docKey(doc),doc]))
  const inverse: Change[] = []
  for(const {kind,id,remove,data} of changes) {
    const key = docKey({kind,id})
    inverse.push(records.get(key) ?? {kind,id,data:{},remove:true})
    if(remove) records.delete(key)
    else records.set(key,{kind,id,data,revision})
  }
  return {docs:Array.from(records.values()), inverse}
}


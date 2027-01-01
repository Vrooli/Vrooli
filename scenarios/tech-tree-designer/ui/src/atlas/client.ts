import { Code,ConnectError,createClient } from '@connectrpc/connect'
import { AtlasService } from '@vrooli/proto-types/tech-tree-designer/v1/atlas/atlas_pb'
import { graphClient } from '../api/techTree'
import { transport } from '../api/client'
import type { Change, Document, SystemItem, World } from './model'
import { uid } from './model'

export const workspace = createClient(AtlasService, transport)
export interface Snapshot {world: World; docs: Document[]}
export interface Inventory {
  systems: SystemItem[]
  source: string
  revision?: string
  warnings?: string[]
  observedAt?: string
}
export async function inventory(signal: AbortSignal): Promise<Inventory> {
  return graphClient.listSystems({}, {signal})
}
export async function worldsList(signal?: AbortSignal) {
  const worlds: World[] = []
  let cursor = ''
  do {
    const page = await workspace.listWorlds({cursor}, {signal})
    worlds.push(...page.worlds)
    cursor = page.nextCursor
  } while (cursor)
  return worlds
}

export async function loadWorld(worldId: string, revision?: number, signal?: AbortSignal, onPage?:(world:World, read:number)=>void): Promise<Snapshot> {
  let cursor = ''
  const docs: Document[] = []
  let world: World | undefined
  do {
    const response = await workspace.loadWorld({worldId, revision: world?.revision ?? revision, cursor, limit:500}, {signal})
    if (!response.world || response.world.id !== worldId || (world && response.world.revision !== world.revision)) {
      throw new Error('Workspace revision changed while reading. Reload to start again.')
    }
    world = response.world
    for (const {kind, id, json, revision: changed} of response.documents) {
      const data: unknown = JSON.parse(json)
      if (!data || typeof data !== 'object' || Array.isArray(data)) throw new Error(`Unreadable ${kind} · ${id}`)
      docs.push({kind,id,data,revision:changed})
    }
    cursor = response.nextCursor
    if(cursor && (world.documentCount??0)>5000) onPage?.(world,docs.length)
  } while (cursor)
  return {world,docs}
}

export async function createWorld(name:string, description:string, source?: World, importOntology = false) {
  const args={name:name.trim(),description:description.trim(),
    importOntology, requestId:uid(), sourceWorldId: source?.id, sourceRevision:source?.revision}
  const created=await sendOnce(()=>workspace.createWorld(args))
  if (!created.world) throw new Error('New world was not returned.')
  return created.world
}
export async function commitChanges(world: World, message: string, changes: Change[], requestId: string) {
  const result = await workspace.commitWorld({worldId:world.id, expectedRevision:world.revision,
    requestId, message, changes:changes.map(({kind,id,data,remove})=>({kind,id,json:remove?'':JSON.stringify(data),remove}))})
  if (!result.world || result.world.id !== world.id) throw new Error('Commit receipt unavailable. Reload history before retrying.')
  return result.world
}

// A lost acknowledgment can be recovered by sending the identical request
// with the same idempotency key, never by issuing a fresh logical write.
export async function sendOnce<T>(request:()=>Promise<T>) {
  try { return await request() } catch(error) {
    if(error instanceof ConnectError && [Code.Unavailable,Code.DeadlineExceeded].includes(error.code)) return request()
    throw error
  }
}
